// Package core is what the Android app runs on: the same vault, codes, scanning
// and sync as on the desktop, behind an interface that gomobile can bind. Lists
// and structures cross as JSON; errors read "code|message".
//
// The vault is locked with a random secret that Android's key store guards, so
// opening it takes a fingerprint or the screen lock. The master password is
// only for bringing synced accounts to another device.
package core

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"latch/internal/gdrive"
	"latch/internal/intake"
	"latch/internal/otp"
	"latch/internal/pairing"
	"latch/internal/qr"
	"latch/internal/strength"
	"latch/internal/syncer"
	"latch/internal/vault"
	"latch/internal/words"
)

const syncTimeout = 2 * time.Minute

// Tokens is implemented by the app on top of Google's sign-in for Android.
// Token returns an access token; renew means Google refused the previous one.
// To report a failure it throws an exception whose message is SignedOut or
// Offline.
type Tokens interface {
	Token(renew bool) (string, error)
}

const (
	SignedOut = "signed-out"
	Offline   = "offline"
)

// Phone is the app's state. All methods may be called from any thread.
type Phone struct {
	vault  *vault.Vault
	intake *intake.Intake
	drive  *gdrive.Drive

	round sync.Mutex // one exchange with Google at a time

	mu     sync.Mutex
	cancel context.CancelFunc // of the running exchange
	lastAt int64
	err    error
	report vault.MergeReport

	// Prepared for Connect: a key to join with, or a password to start with.
	newKey      []byte
	newPassword string
}

// Open prepares the vault in dir. google is empty, or in tests the address of a
// stand-in for Google.
func Open(dir, google string, tokens Tokens) *Phone {
	g := gdrive.New("", "")
	if google != "" {
		g = gdrive.NewAt(google, "", "")
	}
	v := vault.NewSecured(filepath.Join(dir, "vault.latch"))
	return &Phone{vault: v, intake: intake.New(v), drive: g.OpenWith(func(ctx context.Context, renew bool) (string, error) {
		token, err := tokens.Token(renew)
		switch {
		case err == nil && token != "":
			return token, nil
		case err != nil && strings.Contains(err.Error(), SignedOut):
			return "", gdrive.ErrSignedOut
		case err != nil && strings.Contains(err.Error(), Offline):
			return "", gdrive.ErrOffline
		}
		return "", gdrive.ErrBusy
	})}
}

// fail translates errors for the app.
func fail(err error) error {
	if err == nil {
		return nil
	}
	for inner := errors.Unwrap(err); inner != nil; inner = errors.Unwrap(err) {
		err = inner // the innermost says what is wrong
	}
	code := "error"
	switch {
	case errors.Is(err, vault.ErrLocked):
		code = "locked"
	case errors.Is(err, vault.ErrCorrupt), errors.Is(err, vault.ErrWrongPassword):
		// The secret comes from the key store, so it cannot be mistyped.
		return errors.New("corrupt|The accounts on this phone can't be opened")
	case errors.Is(err, gdrive.ErrSignedOut), errors.Is(err, gdrive.ErrNoAccess):
		code = SignedOut
	case errors.Is(err, gdrive.ErrOffline):
		code = Offline
	}
	return errors.New(code + "|" + sentence(err))
}

func sentence(err error) string {
	msg := err.Error()
	return strings.ToUpper(msg[:1]) + msg[1:]
}

func encode(v any, err error) (string, error) {
	if err != nil {
		return "", fail(err)
	}
	b, err := json.Marshal(v)
	return string(b), fail(err)
}

func decode[T any](text string) (v T, err error) {
	return v, json.Unmarshal([]byte(text), &v)
}

// ---- vault ----

// Exists reports whether this phone has a vault.
func (p *Phone) Exists() (bool, error) {
	ok, err := p.vault.Exists()
	return ok || p.vault.HasPrevious(), fail(err)
}

func (p *Phone) Unlocked() bool { return p.vault.Unlocked() }

// Unlock opens the vault with the secret from the key store.
func (p *Phone) Unlock(secret []byte) error {
	pw, err := vault.SecretPassword(secret)
	if err != nil {
		return fail(err)
	}
	err = p.vault.Unlock(pw)
	if errors.Is(err, vault.ErrCorrupt) && p.vault.HasPrevious() {
		// Whatever the older version lacks comes back with the next sync.
		if p.vault.RestorePrevious() == nil {
			err = p.vault.Unlock(pw)
		}
	}
	return fail(err)
}

// Lock closes the vault and wipes everything derived from it.
func (p *Phone) Lock() {
	p.stopRound()
	p.intake.Discard()
	p.Forget()
	p.vault.Lock()
	p.mu.Lock()
	p.lastAt, p.err, p.report = 0, nil, vault.MergeReport{}
	p.mu.Unlock()
}

func (p *Phone) stopRound() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
	}
}

// Create makes an empty vault. It works without sync until Connect.
func (p *Phone) Create(secret []byte) error {
	pw, err := vault.SecretPassword(secret)
	if err != nil {
		return fail(err)
	}
	return fail(p.vault.Create(pw))
}

// ---- connecting ----
//
// First Look, then one of UsePassword, UseCode and NewPassword, then Connect.
// Only Connect needs the vault, so nothing is stored before the user got
// everything right.

type found struct {
	Email    string `json:"email"`
	HasData  bool   `json:"hasData"`  // other devices sync here
	Password bool   `json:"password"` // and one of their passwords opens it
}

// Look reports what is in the Google account.
func (p *Phone) Look() (string, error) {
	ctx, done := p.begin()
	defer done()
	if err := p.drive.Identify(ctx); err != nil {
		return "", fail(err)
	}
	names, err := p.drive.List(ctx)
	return encode(found{
		p.drive.Email, slices.ContainsFunc(names, vault.IsAnySyncFile), slices.ContainsFunc(names, vault.IsKeyFile),
	}, err)
}

// UsePassword opens the synced accounts with the master password of any device.
func (p *Phone) UsePassword(password string) error {
	ctx, done := p.begin()
	defer done()
	key, err := syncer.FindKey(ctx, p.drive, password)
	if errors.Is(err, vault.ErrWrongPassword) {
		return errors.New("wrong-password|That is not your master password")
	}
	if errors.Is(err, vault.ErrCorrupt) { // not about the accounts on this phone
		err = syncer.ErrNoPassword
	}
	if err == nil {
		p.prepare(key, "")
	}
	return fail(err)
}

// CheckCode validates a scanned pairing code or a typed recovery code and
// returns the address of the Google account to use, if known.
func CheckCode(code string) (string, error) {
	key, email, err := codeKey(code)
	clear(key)
	return email, fail(err)
}

func codeKey(code string) (key []byte, email string, err error) {
	code = strings.TrimSpace(code)
	if strings.HasPrefix(code, "LATCH-PAIR") {
		return pairing.Decode(code)
	}
	key, err = words.Decode(code)
	return key, "", err
}

// UseCode opens the synced accounts with a pairing code or recovery code.
func (p *Phone) UseCode(code string) error {
	key, _, err := codeKey(code)
	if err != nil {
		return fail(err)
	}
	ctx, done := p.begin()
	defer done()
	names, err := p.drive.List(ctx)
	if err != nil {
		return fail(err)
	}
	// Joining an empty folder would work, but then there would be no accounts
	// and nobody would know why.
	if prefix := vault.SyncFilePrefix(key); !slices.ContainsFunc(names, func(n string) bool { return vault.IsSyncFile(n, prefix) }) {
		if slices.ContainsFunc(names, vault.IsAnySyncFile) {
			return errors.New("other-code|The accounts in this Google account belong to a different code")
		}
		return errors.New("empty|There are no synced accounts here. Choose the Google account that your other device uses")
	}
	p.prepare(key, "")
	return nil
}

// Strength rates a new password: {"score":0-4,"ok":bool,"hint":string}.
func Strength(password string) string {
	b, _ := json.Marshal(strength.Of(password))
	return string(b)
}

// NewPassword prepares to turn sync on for the first time. Other devices can
// then join with password.
func (p *Phone) NewPassword(password string) error {
	if err := strength.Require(password); err != nil {
		return fail(err)
	}
	p.prepare(nil, password)
	return nil
}

func (p *Phone) prepare(key []byte, password string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	clear(p.newKey)
	p.newKey, p.newPassword = key, password
}

// Forget drops what was prepared for Connect.
func (p *Phone) Forget() { p.prepare(nil, "") }

// Connect turns sync on in the open vault. Accounts on both sides are combined.
func (p *Phone) Connect(deviceName string) error {
	ctx, done := p.begin()
	defer done()
	p.mu.Lock()
	key, password := bytes.Clone(p.newKey), p.newPassword
	p.mu.Unlock()
	defer clear(key)
	var res syncer.Result
	var err error
	switch {
	case key != nil:
		res, err = syncer.Join(ctx, p.vault, p.drive, key, deviceName)
	case password != "":
		if err := p.vault.StartSync(deviceName); err != nil {
			return fail(err)
		}
		if err := p.vault.SetSyncPassword(password); err != nil {
			return fail(errors.Join(err, p.vault.StopSync()))
		}
		res, err = syncer.Sync(ctx, p.vault, p.drive)
	default:
		return errors.New("error|Sign in again")
	}
	if info, infoErr := p.vault.SyncInfo(); infoErr != nil || !info.On {
		return fail(cmp.Or(err, infoErr))
	}
	// Connected. An upload that failed is repeated by the next sync.
	p.Forget()
	if p.drive.Email == "" {
		_ = p.drive.Identify(ctx)
	}
	_ = p.vault.SetSyncAccount(vault.SyncAccount{Email: p.drive.Email})
	p.finish(res.MergeReport, err)
	return nil
}

// SetPassword replaces this phone's master password, which lets other devices
// join.
func (p *Phone) SetPassword(password string) error {
	if err := strength.Require(password); err != nil {
		return fail(err)
	}
	return fail(p.vault.SetSyncPassword(password))
}

// Disconnect turns sync off and keeps the accounts on this phone.
func (p *Phone) Disconnect() error {
	p.stopRound()
	p.round.Lock()
	defer p.round.Unlock()
	return fail(p.vault.StopSync())
}

// Leave deletes everything Latch stores on this phone. The other devices and
// Google Drive keep their copies.
func (p *Phone) Leave() error {
	p.stopRound()
	p.round.Lock()
	defer p.round.Unlock()
	p.intake.Discard()
	return fail(p.vault.Erase())
}

// ---- sync ----

func (p *Phone) begin() (ctx context.Context, done func()) {
	p.round.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	p.mu.Lock()
	p.cancel = cancel
	p.mu.Unlock()
	return ctx, func() {
		cancel()
		p.mu.Lock()
		p.cancel = nil
		p.mu.Unlock()
		p.round.Unlock()
	}
}

func (p *Phone) finish(report vault.MergeReport, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if errors.Is(err, context.DeadlineExceeded) {
		err = gdrive.ErrOffline
	}
	p.err = err
	if err == nil {
		p.lastAt, p.report = time.Now().Unix(), report
	}
}

type status struct {
	On        bool               `json:"on"`
	Password  bool               `json:"password"` // this phone has a master password of its own
	Email     string             `json:"email"`
	Device    string             `json:"device"`
	LastAt    int64              `json:"lastAt"` // Unix seconds; 0 = not since unlocking
	Error     string             `json:"error"`
	SignedOut bool               `json:"signedOut"`
	Passing   bool               `json:"passing"` // the error should resolve itself
	Changed   bool               `json:"changed"` // this round brought changes
	Devices   []vault.SyncDevice `json:"devices"` // the others
	Newer     bool               `json:"newer"`   // another device needs a newer Latch
}

// Sync exchanges changes with the other devices and returns the status.
func (p *Phone) Sync() (string, error) {
	ctx, done := p.begin()
	defer done()
	if !p.vault.Unlocked() {
		return "", fail(vault.ErrLocked)
	}
	if info, err := p.vault.SyncInfo(); err != nil || !info.On {
		return p.status(false)
	}
	res, err := syncer.Sync(ctx, p.vault, p.drive)
	if !p.vault.Unlocked() {
		return "", fail(vault.ErrLocked)
	}
	p.finish(res.MergeReport, err)
	return p.status(res.Changed)
}

// Status describes the last exchange.
func (p *Phone) Status() (string, error) { return p.status(false) }

func (p *Phone) status(changed bool) (string, error) {
	info, err := p.vault.SyncInfo()
	if err != nil {
		return "", fail(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := status{
		On: info.On, Password: info.Password,
		Email: info.Account.Email, Device: info.Name, LastAt: p.lastAt, Changed: changed,
		Devices: append([]vault.SyncDevice{}, p.report.Devices...), Newer: p.report.Newer > 0,
	}
	if p.err != nil {
		code, msg, _ := strings.Cut(fail(p.err).Error(), "|")
		s.Error, s.SignedOut = msg, code == SignedOut
		s.Passing = errors.Is(p.err, gdrive.ErrOffline) || errors.Is(p.err, gdrive.ErrBusy)
	}
	return encode(s, nil)
}

// ---- accounts ----

type account struct {
	ID        string   `json:"id"`
	Counter   bool     `json:"counter"` // codes change on request, not with time
	Issuer    string   `json:"issuer"`
	Account   string   `json:"account"`
	Icon      string   `json:"icon"`
	Tags      []string `json:"tags"`
	Favorite  bool     `json:"favorite"`
	Period    int      `json:"period"`
	DeletedAt int64    `json:"deletedAt"`
}

// Accounts lists all accounts, including trashed ones, without secrets, codes
// or notes.
func (p *Phone) Accounts() (string, error) {
	list := []account{}
	err := p.vault.Read(func(d *vault.Data) {
		for i := range d.Entries {
			e := &d.Entries[i]
			list = append(list, account{
				ID: e.ID, Counter: e.Type == otp.HOTP, Issuer: e.Issuer, Account: e.Account, Icon: e.Icon,
				Tags: append([]string{}, e.Tags...), Favorite: e.Favorite, Period: e.Period, DeletedAt: e.DeletedAt,
			})
		}
	})
	return encode(list, err)
}

type code struct {
	Code       string `json:"code"`
	ValidUntil int64  `json:"validUntil"` // Unix ms; 0 for counter-based codes
}

func codeFor(e *vault.Entry, now time.Time) code {
	c := code{Code: e.Credential().CodeAt(now)}
	if e.Type == otp.TOTP {
		p := int64(e.Period)
		c.ValidUntil = (now.Unix()/p + 1) * p * 1000
	}
	return c
}

// Codes returns the current codes of all accounts that are not in the trash.
func (p *Phone) Codes() (string, error) {
	codes := map[string]code{}
	now := time.Now()
	err := p.vault.Read(func(d *vault.Data) {
		for i := range d.Entries {
			if e := &d.Entries[i]; e.DeletedAt == 0 {
				codes[e.ID] = codeFor(e, now)
			}
		}
	})
	return encode(codes, err)
}

// NextCode advances a counter-based account.
func (p *Phone) NextCode(id string) error { return fail(p.vault.AdvanceCounter(id)) }

// Notes returns the private notes of an account.
func (p *Phone) Notes(id string) (string, error) {
	notes, found := "", false
	err := p.vault.Read(func(d *vault.Data) {
		for i := range d.Entries {
			if d.Entries[i].ID == id {
				notes, found = d.Entries[i].Notes, true
			}
		}
	})
	if err == nil && !found {
		err = vault.ErrNotFound
	}
	return notes, fail(err)
}

// SaveDetails changes the fields that differ between base, which is what the
// editor started from, and next.
func (p *Phone) SaveDetails(id, base, next string) error {
	b, err := decode[vault.Details](base)
	n, err2 := decode[vault.Details](next)
	if err := errors.Join(err, err2); err != nil {
		return fail(err)
	}
	return fail(p.vault.EditDetails(id, b, n))
}

func (p *Phone) SetFavorite(id string, on bool) error { return fail(p.vault.SetFavorite(id, on)) }
func (p *Phone) Trash(id string) error                { return fail(p.vault.Trash(id)) }
func (p *Phone) Restore(id string) error              { return fail(p.vault.Restore(id)) }
func (p *Phone) Delete(id string) error               { return fail(p.vault.Delete(id)) }

// ---- adding ----

// ReadFrame returns the texts of the QR codes in a camera frame, one JSON array.
func ReadFrame(luma []byte, width, height, stride int) string {
	texts := qr.DecodeLuma(luma, width, height, stride)
	b, _ := json.Marshal(append([]string{}, texts...))
	return string(b)
}

// Scanned takes texts from ReadFrame and returns everything scanned so far.
func (p *Phone) Scanned(texts string) (string, error) {
	list, err := decode[[]string](texts)
	if err != nil {
		return "", fail(err)
	}
	return encode(p.intake.Ingest(list, true))
}

// AddScanned adds the chosen scanned accounts.
func (p *Phone) AddScanned(keys string) error {
	list, err := decode[[]string](keys)
	if err == nil {
		_, err = p.intake.Add(list)
	}
	return fail(err)
}

// DiscardScanned forgets everything scanned so far.
func (p *Phone) DiscardScanned() { p.intake.Discard() }

// AddKey adds a time-based account from a typed setup key.
func (p *Phone) AddKey(issuer, name, key string) error {
	_, err := p.intake.AddManual(intake.Manual{
		Issuer: issuer, Account: name, Secret: key, Type: string(otp.TOTP),
		Algorithm: string(otp.SHA1), Digits: 6, Period: 30,
	})
	return fail(err)
}
