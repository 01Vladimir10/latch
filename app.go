package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/trustelem/zxcvbn"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"latch/internal/gdrive"
	"latch/internal/otp"
	"latch/internal/platform"
	"latch/internal/qr"
	"latch/internal/vault"
)

const (
	appName     = "Latch"
	appVersion  = "1.1.1"
	windowClass = "LatchWindow"

	minPasswordScore = 3 // zxcvbn: "safely unguessable"
)

// App is the bridge between the UI and the vault. Every exported method is
// callable from the UI, so none may return more than the UI needs.
type App struct {
	ctx       context.Context
	vault     *vault.Vault
	shell     *platform.Shell
	dataDir   string
	prefsPath string

	mu         sync.Mutex
	prefs      Prefs
	quitting   bool
	previous   uintptr     // window that was active when the shortcut was pressed
	pending    []candidate // scanned but not yet added
	batches    map[int32]map[int]bool
	batch      int32
	batchLen   int
	skipped    int
	unlockedAt time.Time
	failures   int
	retryAt    time.Time
	restore    string // backup file chosen in the open dialog
	clip       clipState

	unlockMu sync.Mutex // serialises password checks
	sync     *cloudSync

	readyOnce sync.Once
	ready     chan struct{} // closed once the browser is locked down
}

type clipState struct {
	token uint32
	timer *time.Timer
}

type candidate struct {
	key  string
	cred *otp.Credential
}

// formatError renders errors as "code|message"; the runtime only passes
// strings on to the UI, which reacts to some of the codes.
func formatError(err error) any {
	code := "error"
	switch {
	case errors.Is(err, vault.ErrWrongPassword):
		code = "wrong-password"
	case errors.Is(err, vault.ErrCorrupt):
		code = "corrupt"
	case errors.Is(err, vault.ErrLocked):
		code = "locked"
	case errors.Is(err, gdrive.ErrCancelled):
		code = "cancelled"
	}
	return code + "|" + sentence(err)
}

// sentence is an error message as the UI shows it.
func sentence(err error) string {
	msg := err.Error()
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	return msg
}

func newApp(dataDir string) *App {
	a := &App{
		dataDir:   dataDir,
		vault:     vault.New(filepath.Join(dataDir, "vault.latch")),
		prefsPath: filepath.Join(dataDir, "preferences.json"),
		ready:     make(chan struct{}),
	}
	a.prefs = loadPrefs(a.prefsPath)
	a.sync = newCloudSync(a.vault, newGoogle(), func(event string) { runtime.EventsEmit(a.ctx, event) })
	return a
}

// ---- lifecycle ----

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	shell, err := platform.StartShell(appName, platform.Events{
		Open:    func() { a.show(false) },
		Hotkey:  a.toggle,
		Lock:    a.Lock,
		Quit:    a.quit,
		Suspend: a.onSuspend,
	})
	if err != nil {
		// Without the shell there is no clipboard or tray support.
		log.Fatalf("shell: %v", err)
	}
	a.shell = shell
	if err := shell.SetHotkey(a.prefs.Hotkey); err != nil {
		log.Printf("hotkey: %v", err)
	}
	go a.watchIdle()
}

func (a *App) domReady(ctx context.Context) {
	a.readyOnce.Do(func() {
		if err := lockDownWebView(ctx); err != nil {
			log.Printf("webview: %v", err)
			_, _ = runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
				Type:    runtime.ErrorDialog,
				Title:   appName,
				Message: "Latch could not secure its window and will close.\n\n" + err.Error(),
			})
			a.quit()
			return
		}
		close(a.ready)
	})
}

func (a *App) shutdown(context.Context) {
	a.clearClipboardNow()
	a.discardPending()
	a.sync.end()
	a.vault.Lock()
	if a.shell != nil {
		a.shell.Close()
	}
}

func (a *App) beforeClose(context.Context) (prevent bool) {
	a.mu.Lock()
	hide := a.prefs.KeepInTray && !a.quitting
	a.mu.Unlock()
	if hide {
		a.HideWindow()
	}
	return hide
}

func (a *App) quit() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	runtime.Quit(a.ctx)
}

func (a *App) onSecondInstance(options.SecondInstanceData) { a.show(false) }

func (a *App) show(summoned bool) {
	previous := uintptr(0)
	if summoned {
		previous = platform.Foreground()
	}
	a.mu.Lock()
	a.previous = previous
	a.mu.Unlock()
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	platform.Activate(platform.FindWindow(windowClass))
	runtime.EventsEmit(a.ctx, "app:shown", summoned)
	a.sync.freshen()
}

func (a *App) toggle() {
	if platform.IsForeground(platform.FindWindow(windowClass)) {
		a.HideWindow()
		return
	}
	a.show(true)
}

func (a *App) onSuspend() {
	lock := false
	_ = a.vault.Read(func(d *vault.Data) { lock = d.Settings.LockOnSuspend })
	if lock {
		a.Lock()
	}
}

func (a *App) watchIdle() {
	for range time.Tick(time.Second) {
		limit := 0
		_ = a.vault.Read(func(d *vault.Data) { limit = d.Settings.AutoLockMinutes })
		a.mu.Lock()
		open := time.Since(a.unlockedAt)
		a.mu.Unlock()
		if shouldAutoLock(limit, platform.IdleTime(), open) {
			a.Lock()
		}
	}
}

// shouldAutoLock decides whether to lock after idle time without input. The
// countdown never starts before the vault was opened, because unlocking does
// not have to involve the keyboard or mouse (accessibility tools, for one).
func shouldAutoLock(limitMinutes int, idle, open time.Duration) bool {
	return limitMinutes > 0 && min(idle, open) >= time.Duration(limitMinutes)*time.Minute
}

// markUnlock restarts the auto-lock countdown. It runs before the vault opens
// so that the watcher can never see an open vault with an old timestamp.
func (a *App) markUnlock() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.unlockedAt = time.Now()
}

// HideWindow hides the window, returning focus to the previous program.
func (a *App) HideWindow() {
	a.mu.Lock()
	previous := a.previous
	a.mu.Unlock()
	platform.HandBack(platform.FindWindow(windowClass), previous)
	runtime.WindowHide(a.ctx)
}

// ---- vault state ----

// State describes what the UI should show.
type State struct {
	Phase       string `json:"phase"` // "new", "locked" or "unlocked"
	HasPrevious bool   `json:"hasPrevious"`
	Version     string `json:"version"`
	DataDir     string `json:"dataDir"`
	MinPassword int    `json:"minPassword"`
}

// GetState returns the current state. It blocks until the window is safe to
// type into; the UI shows nothing before it has the state.
func (a *App) GetState() (State, error) {
	<-a.ready
	s := State{Phase: "unlocked", Version: appVersion, DataDir: a.dataDir, MinPassword: vault.MinPasswordLen}
	if a.vault.Unlocked() {
		return s, nil
	}
	exists, err := a.vault.Exists()
	if err != nil {
		return s, err
	}
	s.Phase = "new"
	if exists {
		s.Phase = "locked"
		s.HasPrevious = a.vault.HasPrevious()
	}
	return s, nil
}

// Strength rates a prospective master password.
type Strength struct {
	Score int    `json:"score"` // 0–4
	OK    bool   `json:"ok"`
	Hint  string `json:"hint"`
}

// PasswordStrength estimates how hard a password is to guess.
func (a *App) PasswordStrength(password string) Strength {
	if len(password) > 256 { // the estimator is super-linear
		return Strength{Score: 4, OK: len(password) <= 1024}
	}
	score := zxcvbn.PasswordStrength(password, []string{"latch", "vault", "password", "otp"}).Score
	s := Strength{Score: score}
	switch n := len([]rune(password)); {
	case n < vault.MinPasswordLen:
		s.Score = min(score, 2)
		s.Hint = fmt.Sprintf("%d more characters needed", vault.MinPasswordLen-n)
		if vault.MinPasswordLen-n == 1 {
			s.Hint = "1 more character needed"
		}
	case score < minPasswordScore:
		s.Hint = "Too easy to guess. Try four or more unrelated words."
	default:
		s.OK = true
		s.Hint = map[int]string{3: "Good password", 4: "Excellent password"}[score]
	}
	return s
}

func (a *App) requireStrong(password string) error {
	if s := a.PasswordStrength(password); !s.OK {
		return errors.New("choose a stronger password")
	}
	return nil
}

// CreateVault sets up a new vault.
func (a *App) CreateVault(password string) error {
	if err := a.requireStrong(password); err != nil {
		return err
	}
	a.markUnlock()
	if err := a.vault.Create(password); err != nil {
		return err
	}
	a.sync.begin()
	a.applyCapturePolicy()
	return nil
}

// Unlock opens the vault.
func (a *App) Unlock(password string) error {
	return a.guard(func() error {
		a.markUnlock()
		if err := a.vault.Unlock(password); err != nil {
			return err
		}
		a.sync.begin()
		a.applyCapturePolicy()
		return nil
	})
}

// guard slows down repeated wrong passwords typed into the running app. The
// defence against offline guessing is Argon2id, not this.
func (a *App) guard(check func() error) error {
	a.unlockMu.Lock()
	defer a.unlockMu.Unlock()
	a.mu.Lock()
	wait := time.Until(a.retryAt)
	a.mu.Unlock()
	if wait > 0 {
		return fmt.Errorf("too many attempts — try again in %d seconds", int(wait.Seconds())+1)
	}
	err := check()
	a.mu.Lock()
	defer a.mu.Unlock()
	if errors.Is(err, vault.ErrWrongPassword) {
		a.failures++
		if a.failures >= 5 {
			a.retryAt = time.Now().Add(min(time.Second<<min(a.failures-4, 6), time.Minute))
		}
	} else if err == nil {
		a.failures = 0
	}
	return err
}

// Lock closes the vault and wipes everything derived from it.
func (a *App) Lock() {
	a.discardPending()
	a.sync.end()
	a.vault.Lock()
	runtime.EventsEmit(a.ctx, "vault:locked")
}

// RestorePrevious recovers from a damaged vault file.
func (a *App) RestorePrevious() error { return a.vault.RestorePrevious() }

// ChangePassword replaces the master password.
func (a *App) ChangePassword(current, next string) error {
	if err := a.requireStrong(next); err != nil {
		return err
	}
	return a.guard(func() error { return a.vault.ChangePassword(current, next) })
}

// ---- accounts ----

// Account is what the list shows. It never includes secrets, codes or notes.
type Account struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Issuer    string   `json:"issuer"`
	Account   string   `json:"account"`
	Icon      string   `json:"icon"`
	Tags      []string `json:"tags"`
	Favorite  bool     `json:"favorite"`
	Digits    int      `json:"digits"`
	Period    int      `json:"period"`
	Algorithm string   `json:"algorithm"`
	CreatedAt int64    `json:"createdAt"`
	DeletedAt int64    `json:"deletedAt"`
}

// Overview is the full list plus backup status.
type Overview struct {
	Accounts     []Account `json:"accounts"`
	LastBackupAt int64     `json:"lastBackupAt"`
	NeedsBackup  bool      `json:"needsBackup"`
}

// GetOverview lists all accounts.
func (a *App) GetOverview() (Overview, error) {
	o := Overview{Accounts: []Account{}}
	err := a.vault.Read(func(d *vault.Data) {
		o.LastBackupAt = d.LastBackupAt
		for i := range d.Entries {
			e := &d.Entries[i]
			o.Accounts = append(o.Accounts, Account{
				ID: e.ID, Type: string(e.Type), Issuer: e.Issuer, Account: e.Account, Icon: e.Icon,
				Tags: append([]string{}, e.Tags...), Favorite: e.Favorite, Digits: e.Digits, Period: e.Period,
				Algorithm: string(e.Algorithm), CreatedAt: e.CreatedAt, DeletedAt: e.DeletedAt,
			})
			o.NeedsBackup = o.NeedsBackup || e.DeletedAt == 0 && e.CreatedAt > d.LastBackupAt
		}
	})
	return o, err
}

// Code is a currently valid code.
type Code struct {
	Code       string `json:"code"`
	ValidUntil int64  `json:"validUntil"` // Unix ms; 0 for counter-based codes
}

func codeFor(e *vault.Entry, now time.Time) Code {
	c := Code{Code: e.Credential().CodeAt(now)}
	if e.Type == otp.TOTP {
		p := int64(e.Period)
		c.ValidUntil = (now.Unix()/p + 1) * p * 1000
	}
	return c
}

// GetCodes returns the codes of all active accounts, or nothing while codes
// are hidden in settings.
func (a *App) GetCodes() (map[string]Code, error) {
	codes := map[string]Code{}
	now := time.Now()
	err := a.vault.Read(func(d *vault.Data) {
		if d.Settings.HideCodes {
			return
		}
		for i := range d.Entries {
			if e := &d.Entries[i]; e.DeletedAt == 0 {
				codes[e.ID] = codeFor(e, now)
			}
		}
	})
	return codes, err
}

// RevealCode returns a single code regardless of the hide setting.
func (a *App) RevealCode(id string) (Code, error) {
	var c Code
	err := a.withEntry(id, func(e *vault.Entry) error { c = codeFor(e, time.Now()); return nil })
	return c, err
}

func (a *App) withEntry(id string, fn func(*vault.Entry) error) error {
	result := vault.ErrNotFound
	if err := a.vault.Read(func(d *vault.Data) {
		for i := range d.Entries {
			if d.Entries[i].ID == id {
				result = fn(&d.Entries[i])
				return
			}
		}
	}); err != nil {
		return err
	}
	return result
}

// CopyCode puts the current code on the clipboard without passing it through
// the UI. It returns after how many seconds the clipboard will be cleared.
func (a *App) CopyCode(id string) (int, error) {
	var code string
	if err := a.withEntry(id, func(e *vault.Entry) error {
		if e.DeletedAt != 0 {
			return errors.New("restore this account from the trash first")
		}
		code = e.Credential().CodeAt(time.Now())
		return nil
	}); err != nil {
		return 0, err
	}
	return a.copySecret(code)
}

func (a *App) copySecret(text string) (int, error) {
	seconds := 0
	if err := a.vault.Read(func(d *vault.Data) { seconds = d.Settings.ClipboardClearSeconds }); err != nil {
		return 0, err
	}
	token, err := a.shell.CopySecret(text)
	if err != nil {
		return 0, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.clip.timer != nil {
		a.clip.timer.Stop()
	}
	a.clip = clipState{token: token}
	if seconds > 0 {
		a.clip.timer = time.AfterFunc(time.Duration(seconds)*time.Second, func() { a.clearClipboard(token) })
	}
	return seconds, nil
}

func (a *App) clearClipboard(token uint32) {
	for range 5 { // another program may be holding the clipboard open
		if a.shell.ClearClipboard(token) == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

func (a *App) clearClipboardNow() {
	a.mu.Lock()
	clip := a.clip
	a.clip = clipState{}
	a.mu.Unlock()
	if clip.timer != nil {
		clip.timer.Stop()
	}
	if clip.token != 0 && a.shell != nil {
		_ = a.shell.ClearClipboard(clip.token)
	}
}

// NextCode advances a counter-based account.
func (a *App) NextCode(id string) (Code, error) {
	if err := a.vault.AdvanceCounter(id); err != nil {
		return Code{}, err
	}
	return a.RevealCode(id)
}

// GetNotes returns the private notes of an account.
func (a *App) GetNotes(id string) (string, error) {
	var notes string
	err := a.withEntry(id, func(e *vault.Entry) error { notes = e.Notes; return nil })
	return notes, err
}

// SaveDetails updates the editable fields of an account that differ from base,
// which is what the editor last loaded or saved.
func (a *App) SaveDetails(id string, base, next vault.Details) error {
	return a.vault.EditDetails(id, base, next)
}

// SetFavorite pins or unpins an account.
func (a *App) SetFavorite(id string, favorite bool) error { return a.vault.SetFavorite(id, favorite) }

// TrashAccount moves an account to the trash.
func (a *App) TrashAccount(id string) error { return a.vault.Trash(id) }

// RestoreAccount takes an account out of the trash.
func (a *App) RestoreAccount(id string) error { return a.vault.Restore(id) }

// DeleteAccount permanently deletes a trashed account.
func (a *App) DeleteAccount(id string) error { return a.vault.Delete(id) }

// Secret is the setup data needed to move an account to another device.
type Secret struct {
	Key string `json:"key"`
	QR  string `json:"qr"` // data: URL
}

// RevealSecret shows an account's setup key after re-entering the password.
func (a *App) RevealSecret(id, password string) (Secret, error) {
	if err := a.guard(func() error { return a.vault.VerifyPassword(password) }); err != nil {
		return Secret{}, err
	}
	var s Secret
	err := a.withEntry(id, func(e *vault.Entry) error {
		c := e.Credential()
		img, err := qr.Encode(c.URI(), 5)
		if err != nil {
			return errors.New("the QR code could not be created")
		}
		s = Secret{Key: otp.EncodeSecret(c.Secret), QR: "data:image/png;base64," + base64.StdEncoding.EncodeToString(img)}
		return nil
	})
	return s, err
}

// ---- adding accounts ----

// ManualEntry is the "enter a setup key" form.
type ManualEntry struct {
	Issuer    string `json:"issuer"`
	Account   string `json:"account"`
	Secret    string `json:"secret"`
	Type      string `json:"type"`
	Algorithm string `json:"algorithm"`
	Digits    int    `json:"digits"`
	Period    int    `json:"period"`
	Counter   uint64 `json:"counter"`
}

// AddManual adds an account from a typed setup key and returns its ID.
func (a *App) AddManual(m ManualEntry) (string, error) {
	secret, err := otp.DecodeSecret(m.Secret)
	if err != nil {
		return "", err
	}
	defer clear(secret)
	c := &otp.Credential{
		Type: otp.Type(m.Type), Issuer: m.Issuer, Account: m.Account, Secret: secret,
		Algorithm: otp.Algorithm(m.Algorithm), Digits: m.Digits, Period: m.Period, Counter: m.Counter,
	}
	if c.Type == otp.HOTP {
		c.Period = 0
	} else {
		c.Counter = 0
	}
	if err := c.Validate(); err != nil {
		return "", err
	}
	if a.vault.HasCredential(c) {
		return "", errors.New("you already have an account with this setup key")
	}
	ids, err := a.vault.Add(vault.NewEntry{Credential: c, Details: vault.Details{Issuer: m.Issuer, Account: m.Account}})
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// Preview describes a scanned account before it is added.
type Preview struct {
	Key       string `json:"key"`
	Issuer    string `json:"issuer"`
	Account   string `json:"account"`
	Type      string `json:"type"`
	Duplicate bool   `json:"duplicate"`
}

// ScanResult is everything scanned since the dialog was opened.
type ScanResult struct {
	Found     bool      `json:"found"` // whether this particular scan contained setup codes
	Accounts  []Preview `json:"accounts"`
	Skipped   int       `json:"skipped"`
	BatchGot  int       `json:"batchGot"` // Google Authenticator exports span several codes
	BatchSize int       `json:"batchSize"`
}

// ScanText accepts pasted setup links, one per line.
func (a *App) ScanText(text string) (ScanResult, error) {
	if len(text) > 1<<20 {
		return ScanResult{}, errors.New("that is too much text")
	}
	return a.ingest(strings.Fields(strings.ReplaceAll(text, "\x00", "")), true)
}

// ScanImage looks for setup codes in a base64-encoded image file.
func (a *App) ScanImage(b64 string) (ScanResult, error) {
	img, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ScanResult{}, qr.ErrImage
	}
	texts, err := qr.DecodeImage(img)
	if err != nil {
		return ScanResult{}, err
	}
	if len(texts) == 0 {
		return ScanResult{}, errors.New("no QR code found in that image")
	}
	return a.ingest(texts, true)
}

// ScanFrame looks for setup codes in a camera frame. Finding none is normal.
func (a *App) ScanFrame(b64 string) (ScanResult, error) {
	img, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ScanResult{}, qr.ErrImage
	}
	texts, err := qr.DecodeFrame(img)
	if err != nil {
		return ScanResult{}, err
	}
	return a.ingest(texts, false)
}

// ScanScreen looks for setup codes on all monitors. The picture never leaves
// memory and is discarded right after.
func (a *App) ScanScreen() (ScanResult, error) {
	if !a.vault.Unlocked() {
		return ScanResult{}, vault.ErrLocked
	}
	img, err := platform.CaptureScreens(platform.FindWindow(windowClass))
	a.applyCapturePolicy()
	if err != nil {
		return ScanResult{}, err
	}
	texts := qr.Decode(img)
	if len(texts) == 0 {
		return ScanResult{}, errors.New("no QR code found on your screen — make sure it is fully visible")
	}
	return a.ingest(texts, true)
}

func (a *App) ingest(texts []string, strict bool) (ScanResult, error) {
	if !a.vault.Unlocked() {
		return ScanResult{}, vault.ErrLocked
	}
	var creds []*otp.Credential
	var firstErr error
	found := false
	a.mu.Lock()
	for _, t := range texts {
		if otp.IsMigrationURI(t) {
			b, err := otp.ParseMigrationURI(t)
			if err != nil {
				firstErr = errors.Join(firstErr, err)
				continue
			}
			found = true
			if a.batches == nil {
				a.batches = map[int32]map[int]bool{}
			}
			if a.batches[b.ID] == nil {
				a.batches[b.ID] = map[int]bool{}
			}
			if !a.batches[b.ID][b.Index] {
				a.batches[b.ID][b.Index] = true
				a.skipped += b.Skipped
			}
			a.batch, a.batchLen = b.ID, b.Size
			creds = append(creds, b.Credentials...)
			continue
		}
		c, err := otp.ParseURI(t)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		found = true
		creds = append(creds, c)
	}
	for _, c := range creds {
		dup := false
		for _, p := range a.pending {
			if p.cred.URI() == c.URI() {
				dup = true
				break
			}
		}
		if !dup && len(a.pending) < 5000 {
			a.pending = append(a.pending, candidate{key: fmt.Sprint(len(a.pending)), cred: c})
		}
	}
	pending := append([]candidate(nil), a.pending...)
	res := ScanResult{Found: found, Accounts: []Preview{}, Skipped: a.skipped, BatchGot: len(a.batches[a.batch]), BatchSize: a.batchLen}
	a.mu.Unlock()
	if !a.vault.Unlocked() { // locked while we were decoding
		a.discardPending()
		return ScanResult{}, vault.ErrLocked
	}

	if !found && strict {
		if firstErr == nil {
			firstErr = otp.ErrNotOTP
		}
		return ScanResult{}, firstErr
	}
	for _, p := range pending {
		res.Accounts = append(res.Accounts, Preview{
			Key: p.key, Issuer: p.cred.Issuer, Account: p.cred.Account, Type: string(p.cred.Type),
			Duplicate: a.vault.HasCredential(p.cred),
		})
	}
	return res, nil
}

// AddScanned adds the chosen scanned accounts and returns their IDs.
func (a *App) AddScanned(keys []string) ([]string, error) {
	chosen := map[string]bool{}
	for _, k := range keys {
		chosen[k] = true
	}
	var items []vault.NewEntry
	a.mu.Lock()
	for _, p := range a.pending {
		if !chosen[p.key] {
			continue
		}
		d := vault.Details{Issuer: p.cred.Issuer, Account: p.cred.Account}
		if strings.TrimSpace(d.Issuer+d.Account) == "" {
			d.Issuer = "Unnamed account"
		}
		items = append(items, vault.NewEntry{Credential: p.cred, Details: d})
	}
	a.mu.Unlock()
	if len(items) == 0 {
		return nil, errors.New("choose at least one account")
	}
	ids, err := a.vault.Add(items...)
	if err != nil {
		return nil, err
	}
	a.discardPending()
	return ids, nil
}

// DiscardScanned forgets everything scanned so far.
func (a *App) DiscardScanned() { a.discardPending() }

func (a *App) discardPending() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.pending {
		clear(p.cred.Secret)
	}
	a.pending, a.batches, a.batch, a.batchLen, a.skipped = nil, nil, 0, 0, 0
}

// ---- backups ----

var backupFilter = []runtime.FileFilter{{DisplayName: "Latch backup (*.latch)", Pattern: "*.latch"}}

// ExportBackup asks where to save an encrypted backup. It returns the path,
// or an empty string if the user cancelled.
func (a *App) ExportBackup(password string) (string, error) {
	if err := a.guard(func() error { return a.vault.VerifyPassword(password) }); err != nil {
		return "", err
	}
	path, err := saveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Save encrypted backup",
		DefaultFilename: "Latch backup " + time.Now().Format("2006-01-02") + ".latch",
		Filters:         backupFilter,
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".latch") {
		path += ".latch"
	}
	return path, a.vault.WriteBackup(path, password)
}

// ChooseBackup asks for a backup file and returns its name, or an empty
// string if the user cancelled.
func (a *App) ChooseBackup() (string, error) {
	path, err := openFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a Latch backup", Filters: backupFilter})
	if err != nil || path == "" {
		return "", err
	}
	a.mu.Lock()
	a.restore = path
	a.mu.Unlock()
	return filepath.Base(path), nil
}

// ImportBackup merges the chosen backup into the vault.
func (a *App) ImportBackup(password string) (vault.ImportResult, error) {
	a.mu.Lock()
	path := a.restore
	a.mu.Unlock()
	if path == "" {
		return vault.ImportResult{}, errors.New("choose a backup file first")
	}
	return a.vault.ImportBackup(path, password)
}

// ---- settings ----

// GetSettings returns the settings stored in the vault.
func (a *App) GetSettings() (vault.Settings, error) {
	var s vault.Settings
	err := a.vault.Read(func(d *vault.Data) { s = d.Settings })
	return s, err
}

// SetSettings stores settings in the vault.
func (a *App) SetSettings(s vault.Settings) error {
	if err := a.vault.SetSettings(s); err != nil {
		return err
	}
	a.applyCapturePolicy()
	return nil
}

func (a *App) applyCapturePolicy() {
	block := true
	_ = a.vault.Read(func(d *vault.Data) { block = d.Settings.BlockScreenCapture })
	if hwnd := platform.FindWindow(windowClass); hwnd != 0 {
		if err := platform.ExcludeFromCapture(hwnd, block); err != nil {
			log.Printf("capture policy: %v", err)
		}
	}
}

// GetPrefs returns the preferences that apply before unlocking.
func (a *App) GetPrefs() Prefs {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prefs
}

// SetPrefs stores preferences and applies them.
func (a *App) SetPrefs(p Prefs) error {
	p.normalize()
	a.mu.Lock()
	old := a.prefs
	a.mu.Unlock()
	if p.Hotkey != old.Hotkey {
		if err := a.shell.SetHotkey(p.Hotkey); err != nil {
			_ = a.shell.SetHotkey(old.Hotkey)
			return err
		}
	}
	if err := savePrefs(a.prefsPath, p); err != nil {
		return err
	}
	a.mu.Lock()
	a.prefs = p
	a.mu.Unlock()
	return nil
}

// GetAutostart reports whether the app starts with Windows.
func (a *App) GetAutostart() bool { return platform.Autostart(appName) }

// SetAutostart makes the app start hidden with Windows.
func (a *App) SetAutostart(enabled bool) error { return platform.SetAutostart(appName, enabled) }
