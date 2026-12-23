package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"latch/internal/gdrive"
	"latch/internal/pairing"
	"latch/internal/qr"
	"latch/internal/syncer"
	"latch/internal/vault"
	"latch/internal/words"
)

// googleClient is "id|secret" of the Google OAuth client, set by the build
// script. Without it, sync is not offered.
var googleClient string

func realGoogle() *gdrive.Google {
	id, secret, ok := strings.Cut(googleClient, "|")
	if !ok {
		return nil
	}
	return gdrive.New(id, secret)
}

const (
	syncSettle  = 2 * time.Second // wait for more edits before uploading
	syncEvery   = 5 * time.Minute
	syncTimeout = 2 * time.Minute
)

var errNoGoogle = errors.New("this copy of Latch was built without Google Drive support")

// cloudSync keeps the vault in step with Google Drive while it is unlocked.
// There is nothing it could do while locked: the sync key is in the vault.
type cloudSync struct {
	vault  *vault.Vault
	google *gdrive.Google // nil if this build has none
	emit   func(event string)

	changed chan struct{} // something to sync soon
	round   sync.Mutex    // one exchange at a time

	mu       sync.Mutex
	session  context.Context // ends when the vault is locked; nil while locked
	stop     context.CancelFunc
	drive    *gdrive.Drive      // the account in use, once needed
	pending  *gdrive.Drive      // signed in, but sync is not turned on yet
	giveUp   context.CancelFunc // ends the sign-in that is waiting for the browser
	abort    context.CancelFunc // ends the running round
	running  bool
	lastAt   time.Time
	err      error
	report   vault.MergeReport
	attempts int // counts sign-ins, so that a late one cannot replace a newer
}

func newCloudSync(v *vault.Vault, g *gdrive.Google, emit func(string)) *cloudSync {
	s := &cloudSync{vault: v, google: g, emit: emit, changed: make(chan struct{}, 1)}
	v.OnChange = s.soon
	return s
}

// soon asks for a round shortly. It never blocks.
func (s *cloudSync) soon() {
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// begin starts syncing for a vault that was just unlocked.
func (s *cloudSync) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.google == nil || s.session != nil {
		return
	}
	s.session, s.stop = context.WithCancel(context.Background())
	go s.loop(s.session)
}

// end stops everything and forgets the sign-in. It runs before the vault is
// locked.
func (s *cloudSync) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil {
		s.stop()
	}
	s.session, s.stop, s.giveUp, s.abort = nil, nil, nil, nil
	s.drive, s.pending = nil, nil
	s.running, s.lastAt, s.err, s.report = false, time.Time{}, nil, vault.MergeReport{}
}

// freshen syncs when the window is opened, unless that just happened.
func (s *cloudSync) freshen() {
	s.mu.Lock()
	stale := s.session != nil && time.Since(s.lastAt) > time.Minute
	s.mu.Unlock()
	if stale {
		s.soon()
	}
}

func (s *cloudSync) loop(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.changed:
			timer.Reset(syncSettle)
			continue
		case <-timer.C:
		}
		if s.run(ctx) != nil {
			failures++
		} else {
			failures = 0
		}
		timer.Reset(syncPause(failures))
	}
}

// syncPause is the time until the next round after a number of failed ones.
func syncPause(failures int) time.Duration {
	if failures == 0 {
		return syncEvery
	}
	return min(30*time.Second<<min(failures-1, 5), 15*time.Minute)
}

// run does one exchange. It does nothing while sync is off.
func (s *cloudSync) run(session context.Context) error {
	s.round.Lock()
	defer s.round.Unlock()
	info, err := s.vault.SyncInfo()
	if err != nil || !info.On {
		return err
	}
	if info.Account.Token == "" {
		s.finish(session, nil, gdrive.ErrSignedOut)
		return gdrive.ErrSignedOut
	}
	s.mu.Lock()
	if session.Err() != nil {
		s.mu.Unlock()
		return session.Err()
	}
	if s.drive == nil || s.drive.RefreshToken() != info.Account.Token {
		s.drive = s.google.Open(info.Account.Token)
	}
	drive := s.drive
	ctx, cancel := context.WithTimeout(session, syncTimeout)
	defer cancel()
	s.running, s.abort = true, cancel
	s.mu.Unlock()
	s.emit("sync:status")

	res, err := syncer.Sync(ctx, s.vault, drive)
	s.finish(session, &res.MergeReport, err)
	return err
}

// finish records how a round went and tells the UI.
func (s *cloudSync) finish(session context.Context, report *vault.MergeReport, err error) {
	s.mu.Lock()
	if session.Err() != nil {
		s.mu.Unlock()
		return // locked meanwhile
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = gdrive.ErrOffline
	}
	s.running, s.err = false, err
	if err == nil {
		s.lastAt, s.report = time.Now(), *report
	}
	s.mu.Unlock()
	if report != nil && report.Changed {
		s.emit("vault:changed")
	}
	s.emit("sync:status")
}

func (s *cloudSync) current() (context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.google == nil {
		return nil, errNoGoogle
	}
	if s.session == nil {
		return nil, vault.ErrLocked
	}
	return s.session, nil
}

// SyncStatus is what the settings page shows.
type SyncStatus struct {
	Available   bool               `json:"available"`
	On          bool               `json:"on"`
	NeedsSignIn bool               `json:"needsSignIn"`
	Attention   bool               `json:"attention"` // will not resolve itself
	Running     bool               `json:"running"`
	Email       string             `json:"email"`
	Device      string             `json:"device"`
	LastAt      int64              `json:"lastAt"` // Unix seconds; 0 = not since unlocking
	Error       string             `json:"error"`
	Devices     []vault.SyncDevice `json:"devices"` // the others
	Damaged     int                `json:"damaged"`
	Newer       int                `json:"newer"`
}

func (s *cloudSync) status() (SyncStatus, error) {
	st := SyncStatus{Available: s.google != nil, Devices: []vault.SyncDevice{}}
	info, err := s.vault.SyncInfo()
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st.On = info.On
	if !info.On {
		return st, nil
	}
	st.Email, st.Device, st.Running = info.Account.Email, info.Name, s.running
	st.NeedsSignIn = info.Account.Token == "" || errors.Is(s.err, gdrive.ErrSignedOut) || errors.Is(s.err, gdrive.ErrNoAccess)
	if !s.lastAt.IsZero() {
		st.LastAt = s.lastAt.Unix()
	}
	if s.err != nil {
		st.Error = sentence(cause(s.err))
	}
	st.Devices = append(st.Devices, s.report.Devices...)
	st.Damaged, st.Newer = s.report.Damaged, s.report.Newer
	passing := s.err == nil || errors.Is(s.err, gdrive.ErrOffline) || errors.Is(s.err, gdrive.ErrBusy)
	st.Attention = st.NeedsSignIn || !passing || st.Newer > 0
	return st, nil
}

// cause drops what Latch was doing when something failed: the user only needs
// to know what is wrong.
func cause(err error) error {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err
		}
		err = inner
	}
}

// Connection is the result of signing in to Google.
type Connection struct {
	Email    string `json:"email"`
	HasData  bool   `json:"hasData"`  // another device already syncs there
	Password bool   `json:"password"` // and can be joined with its master password
	Resumed  bool   `json:"resumed"`  // sync was on and continues
}

// connect signs in to Google. If sync is already on it continues; otherwise
// the sign-in is kept until start or join.
func (s *cloudSync) connect(open func(string) error) (Connection, error) {
	session, err := s.current()
	if err != nil {
		return Connection{}, err
	}
	ctx, cancel := context.WithCancel(session)
	defer cancel()
	s.mu.Lock()
	if s.giveUp != nil {
		s.giveUp() // only the latest attempt counts
	}
	s.giveUp, s.pending = cancel, nil
	s.attempts++
	attempt := s.attempts
	s.mu.Unlock()

	drive, err := s.google.SignIn(ctx, open)
	if err != nil {
		if ctx.Err() != nil {
			err = gdrive.ErrCancelled
		}
		return Connection{}, err
	}
	c := Connection{Email: drive.Email}
	info, err := s.vault.SyncInfo()
	if err != nil {
		return Connection{}, err
	}
	if info.On {
		if ctx.Err() != nil {
			return Connection{}, gdrive.ErrCancelled
		}
		if err := s.vault.SetSyncAccount(vault.SyncAccount{Email: drive.Email, Token: drive.RefreshToken()}); err != nil {
			return Connection{}, err
		}
		c.Resumed = true
		go s.run(session)
		return c, nil
	}
	names, err := drive.List(ctx)
	if err != nil {
		if ctx.Err() != nil {
			err = gdrive.ErrCancelled
		}
		return Connection{}, err
	}
	c.HasData = slices.ContainsFunc(names, vault.IsAnySyncFile)
	c.Password = slices.ContainsFunc(names, vault.IsKeyFile)
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || attempt != s.attempts {
		return Connection{}, gdrive.ErrCancelled
	}
	s.pending, s.giveUp = drive, nil
	return c, nil
}

// disconnect abandons a sign-in that has not been used yet.
func (s *cloudSync) disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.giveUp != nil {
		s.giveUp()
	}
	s.giveUp, s.pending = nil, nil
	s.attempts++
}

func (s *cloudSync) signedIn() (*gdrive.Drive, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		return nil, errors.New("sign in to Google first")
	}
	return s.pending, nil
}

// adopt makes the pending sign-in the one that sync uses.
func (s *cloudSync) adopt(drive *gdrive.Drive) error {
	err := s.vault.SetSyncAccount(vault.SyncAccount{Email: drive.Email, Token: drive.RefreshToken()})
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil && s.session != nil {
		s.drive, s.pending = drive, nil
	}
	return err
}

func deviceName() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "Windows PC"
	}
	return name
}

// offerPassword lets other devices join with the master password, if they
// can't already. The password is only at hand right after unlocking.
func (s *cloudSync) offerPassword(password string) {
	if info, err := s.vault.SyncInfo(); err == nil && info.On && !info.Password {
		go func() { _ = s.vault.SetSyncPassword(password) }() // tried again next time
	}
}

// start turns sync on with a new key. The caller has checked the password.
func (s *cloudSync) start(password string) error {
	session, err := s.current()
	if err != nil {
		return err
	}
	drive, err := s.signedIn()
	if err != nil {
		return err
	}
	if err := s.vault.StartSync(deviceName()); err != nil {
		return err
	}
	if err := s.vault.SetSyncPassword(password); err != nil {
		return err
	}
	if err := s.adopt(drive); err != nil {
		return err
	}
	go s.run(session)
	return nil
}

// join connects this device to the others, using their recovery code.
func (s *cloudSync) join(code string) error {
	return s.joinWith(func(context.Context, syncer.Store) ([]byte, error) { return words.Decode(code) })
}

// joinWithPassword connects this device to the others, using the password of
// any of them.
func (s *cloudSync) joinWithPassword(password string) error {
	return s.joinWith(func(ctx context.Context, store syncer.Store) ([]byte, error) {
		return syncer.FindKey(ctx, store, password)
	})
}

func (s *cloudSync) joinWith(find func(context.Context, syncer.Store) ([]byte, error)) error {
	session, err := s.current()
	if err != nil {
		return err
	}
	drive, err := s.signedIn()
	if err != nil {
		return err
	}
	s.round.Lock()
	defer s.round.Unlock()
	ctx, cancel := context.WithTimeout(session, syncTimeout)
	defer cancel()
	key, err := find(ctx, drive)
	if err != nil {
		return cause(err)
	}
	defer clear(key)
	res, err := syncer.Join(ctx, s.vault, drive, key, deviceName())
	info, infoErr := s.vault.SyncInfo()
	if infoErr != nil {
		return infoErr
	}
	if !info.On {
		return cause(err)
	}
	// Joined, even if this device's own file could not be uploaded yet.
	if err := s.adopt(drive); err != nil {
		return err
	}
	s.finish(session, &res.MergeReport, err)
	if err != nil {
		s.soon()
	}
	return nil
}

func (s *cloudSync) turnOff() error {
	s.mu.Lock()
	if s.abort != nil {
		s.abort() // do not wait for a slow network
	}
	s.mu.Unlock()
	s.round.Lock()
	defer s.round.Unlock()
	if err := s.vault.StopSync(); err != nil {
		return err
	}
	// The sign-in is only forgotten here. Withdrawing it at Google would sign
	// out the other devices as well.
	s.mu.Lock()
	s.drive, s.err, s.lastAt, s.report = nil, nil, time.Time{}, vault.MergeReport{}
	s.mu.Unlock()
	s.emit("sync:status")
	return nil
}

// ---- called by the UI ----

// GetSync describes the state of sync.
func (a *App) GetSync() (SyncStatus, error) { return a.sync.status() }

// ConnectGoogle signs in to Google in the user's browser and returns when that
// is done.
func (a *App) ConnectGoogle() (Connection, error) {
	c, err := a.sync.connect(openBrowser)
	if err == nil {
		a.show(false)
	}
	return c, err
}

// DisconnectGoogle abandons a sign-in before sync was turned on.
func (a *App) DisconnectGoogle() { a.sync.disconnect() }

// StartSync turns sync on and returns the recovery code.
func (a *App) StartSync(password string) ([]string, error) {
	if err := a.guard(func() error { return a.vault.VerifyPassword(password) }); err != nil {
		return nil, err
	}
	if err := a.sync.start(password); err != nil {
		return nil, err
	}
	return a.RecoveryCode(password)
}

// JoinWithPassword connects this device to the others with the master password
// of any of them.
func (a *App) JoinWithPassword(password string) error {
	return a.guard(func() error { return a.sync.joinWithPassword(password) })
}

// JoinSync connects this device to the others.
func (a *App) JoinSync(code string) error { return a.sync.join(code) }

// RecoveryCode returns the 24 words, which are the sync key itself.
func (a *App) RecoveryCode(password string) ([]string, error) {
	var key []byte
	if err := a.guard(func() (err error) { key, err = a.vault.SyncKey(password); return err }); err != nil {
		return nil, err
	}
	defer clear(key)
	return words.Encode(key)
}

// PairingCode returns a QR code that adds a phone, as a data: URL. It holds the
// same key as the recovery code.
func (a *App) PairingCode(password string) (string, error) {
	var key []byte
	if err := a.guard(func() (err error) { key, err = a.vault.SyncKey(password); return err }); err != nil {
		return "", err
	}
	defer clear(key)
	info, err := a.vault.SyncInfo()
	if err != nil {
		return "", err
	}
	text, err := pairing.Encode(key, info.Account.Email)
	if err != nil {
		return "", err
	}
	img, err := qr.Encode(text, 6)
	if err != nil {
		return "", errors.New("the QR code could not be created")
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(img), nil
}

// CopyRecoveryCode puts a recovery code on the clipboard, treated like any
// other copied secret. It returns the seconds until it is cleared, or 0.
func (a *App) CopyRecoveryCode(code string) (int, error) {
	code, err := tidyCode(code)
	if err != nil {
		return 0, err
	}
	return a.copySecret(code)
}

// SaveRecoveryCode asks where to save a recovery code as a text file. It
// returns the path, or an empty string if the user cancelled.
func (a *App) SaveRecoveryCode(code string) (string, error) {
	code, err := tidyCode(code)
	if err != nil {
		return "", err
	}
	path, err := saveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save recovery code",
		DefaultFilename: "Latch recovery code.txt",
		Filters:         []runtime.FileFilter{{DisplayName: "Text file (*.txt)", Pattern: "*.txt"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".txt") {
		path += ".txt"
	}
	if err := os.WriteFile(path, []byte(recoveryFile(code, time.Now())), 0o600); err != nil {
		return "", errors.New("the file could not be saved there. Try another folder")
	}
	return path, nil
}

// tidyCode checks a recovery code and returns its full words with single
// spaces.
func tidyCode(code string) (string, error) {
	key, err := words.Decode(code)
	if err != nil {
		return "", err
	}
	defer clear(key)
	list, err := words.Encode(key)
	return strings.Join(list, " "), err
}

func recoveryFile(code string, now time.Time) string {
	return strings.ReplaceAll(`Latch recovery code
Saved `+now.Format("2 January 2006")+`

`+code+`

To get your accounts back on a new device, install Latch, open
Settings > Sync, connect the same Google account and paste the
24 words above.

Anyone who has these words and can open your Google account can
read all your codes. Keep this file out of your Google Drive.
`, "\n", "\r\n")
}

// SyncNow syncs and returns the result.
func (a *App) SyncNow() (SyncStatus, error) {
	session, err := a.sync.current()
	if err != nil {
		return SyncStatus{}, err
	}
	_ = a.sync.run(session) // part of the status
	return a.sync.status()
}

// StopSync turns sync off on this device. All accounts stay.
func (a *App) StopSync() error { return a.sync.turnOff() }
