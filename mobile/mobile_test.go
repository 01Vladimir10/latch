package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"latch/internal/gdrive"
	"latch/internal/gdrive/fakegoogle"
	"latch/internal/otp"
	"latch/internal/pairing"
	"latch/internal/syncer"
	"latch/internal/vault"
	"latch/internal/words"
)

const pcPassword = "violet anchor monsoon ledger"

var secret = bytes.Repeat([]byte{42}, vault.SecretLen)

type tokens struct {
	fake    *fakegoogle.Server
	last    string
	offline bool
	asked   int
}

func (k *tokens) Token(renew bool) (string, error) {
	k.asked++
	if k.offline {
		return "", errors.New("java.lang.Exception: " + Offline)
	}
	if renew || k.last == "" {
		if k.last = k.fake.Access(); k.last == "" {
			return "", errors.New(SignedOut)
		}
	}
	return k.last, nil
}

type world struct {
	t     *testing.T
	fake  *fakegoogle.Server
	url   string
	pc    *vault.Vault
	drive *gdrive.Drive
}

func newWorld(t *testing.T) *world {
	fake := fakegoogle.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	w := &world{t: t, fake: fake, url: server.URL, pc: vault.New(filepath.Join(t.TempDir(), "vault.latch"))}
	w.drive = gdrive.NewAt(server.URL, "", "").OpenWith(func(context.Context, bool) (string, error) { return fake.Access(), nil })
	w.must(w.pc.Create(pcPassword))
	w.must(w.pc.StartSync("PC"))
	w.must(w.pc.SetSyncPassword(pcPassword))
	w.addOnPC("GitHub", "JBSWY3DPEHPK3PXP")
	return w
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) addOnPC(name, key string) {
	w.t.Helper()
	s, err := otp.DecodeSecret(key)
	w.must(err)
	_, err = w.pc.Add(vault.NewEntry{
		Credential: &otp.Credential{Type: otp.TOTP, Issuer: name, Secret: s, Algorithm: otp.SHA1, Digits: 6, Period: 30},
		Details:    vault.Details{Issuer: name},
	})
	w.must(err)
	w.syncPC()
}

func (w *world) syncPC() {
	w.t.Helper()
	_, err := syncer.Sync(w.t.Context(), w.pc, w.drive)
	w.must(err)
}

func (w *world) qr() string {
	w.t.Helper()
	key, err := w.pc.SyncKey(pcPassword)
	w.must(err)
	text, err := pairing.Encode(key, fakegoogle.Email)
	w.must(err)
	return text
}

func (w *world) phone() (*Phone, *tokens, string) {
	k, dir := &tokens{fake: w.fake}, w.t.TempDir()
	return Open(dir, w.url, k), k, dir
}

// pair does what the app does with a scanned code.
func pair(p *Phone, code string) error {
	if err := p.UseCode(code); err != nil {
		return err
	}
	if err := p.Create(secret); err != nil {
		return err
	}
	return p.Connect("Pixel")
}

func names(t *testing.T, p *Phone) string {
	t.Helper()
	text, err := p.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	var list []account
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range list {
		out = append(out, a.Issuer)
	}
	return strings.Join(out, ",")
}

func syncPhone(t *testing.T, p *Phone) (s status) {
	t.Helper()
	text, err := p.Sync()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPairAndSync(t *testing.T) {
	w := newWorld(t)
	p, _, dir := w.phone()
	if on, err := p.Exists(); on || err != nil {
		t.Fatal(on, err)
	}
	if email, err := CheckCode(w.qr()); err != nil || email != fakegoogle.Email {
		t.Fatal(email, err)
	}
	w.must(pair(p, w.qr()))
	if got := names(t, p); got != "GitHub" {
		t.Fatal(got)
	}

	// Both show the same code.
	var codes map[string]code
	for { // not across a change of codes
		before := time.Now().Unix() / 30
		text, err := p.Codes()
		w.must(err)
		w.must(json.Unmarshal([]byte(text), &codes))
		s, _ := otp.DecodeSecret("JBSWY3DPEHPK3PXP")
		want := (&otp.Credential{Type: otp.TOTP, Secret: s, Algorithm: otp.SHA1, Digits: 6, Period: 30}).CodeAt(time.Now())
		if before != time.Now().Unix()/30 {
			continue
		}
		for _, c := range codes {
			if c.Code != want {
				t.Fatal(c.Code, want)
			}
		}
		break
	}

	// Phone to PC and back.
	w.must(p.AddKey("Discord", "me", "KRSX G5CT MVRX EZLU"))
	if s := syncPhone(t, p); s.Error != "" || s.Email != fakegoogle.Email || len(s.Devices) != 1 || s.Devices[0].Name != "PC" {
		t.Fatalf("%+v", s)
	}
	w.addOnPC("Reddit", "GEZDGNBVGY3TQOJQ")
	if s := syncPhone(t, p); !s.Changed || names(t, p) != "GitHub,Discord,Reddit" {
		t.Fatalf("%+v %s", s, names(t, p))
	}
	w.must(w.pc.Read(func(d *vault.Data) {
		if len(d.Entries) != 3 {
			t.Error("the PC did not get the phone's account")
		}
	}))

	// The secret opens it again, nothing else does, and locking closes it.
	p.Lock()
	if _, err := p.Accounts(); err == nil || !strings.HasPrefix(err.Error(), "locked|") {
		t.Fatal(err)
	}
	if err := p.Unlock(make([]byte, vault.SecretLen)); err == nil || !strings.HasPrefix(err.Error(), "corrupt|") {
		t.Fatal(err)
	}
	w.must(p.Unlock(secret))
	file, err := os.ReadFile(filepath.Join(dir, "vault.latch"))
	w.must(err)
	for _, s := range []string{"GitHub", "Discord", fakegoogle.Email} {
		if bytes.Contains(file, []byte(s)) {
			t.Errorf("%s is readable on disk", s)
		}
	}

	// Leaving removes everything here and nothing elsewhere.
	w.must(p.Leave())
	if on, _ := p.Exists(); on {
		t.Error("still there")
	}
	if rest, _ := os.ReadDir(dir); len(rest) != 0 {
		t.Error(rest)
	}
	w.syncPC()
	w.must(pair(p, w.qr()))
	if got := strings.Count(names(t, p), ",") + 1; got != 3 {
		t.Error("lost accounts", got)
	}
}

func TestPairWithWords(t *testing.T) {
	w := newWorld(t)
	p, _, _ := w.phone()
	key, err := w.pc.SyncKey(pcPassword)
	w.must(err)
	list, err := words.Encode(key)
	w.must(err)
	w.must(pair(p, strings.Join(list, " ")))
	if names(t, p) != "GitHub" {
		t.Error(names(t, p))
	}
}

func TestFailedPairingLeavesNothing(t *testing.T) {
	w := newWorld(t)
	other, _ := pairing.Encode(bytes.Repeat([]byte{1}, 32), "")
	p, k, dir := w.phone()
	check(t, "not a code", p, dir, "hello", "error|")
	check(t, "another code", p, dir, other, "other-code|")
	k.offline = true
	check(t, "offline", p, dir, w.qr(), "offline|")
	k.offline = false
	w.fake.Revoke()
	w.fake.Set(func(s *fakegoogle.Server) { s.Deny = true })
	check(t, "signed out", p, dir, w.qr(), "signed-out|")
	w.fake.Set(func(s *fakegoogle.Server) { s.Deny, s.Status = false, 503 })
	check(t, "busy", p, dir, w.qr(), "error|")
	w.fake.Set(func(s *fakegoogle.Server) { s.Status = 0 })
	w.fake.Empty()
	check(t, "empty", p, dir, w.qr(), "empty|")
}

func check(t *testing.T, name string, p *Phone, dir, code, want string) {
	t.Helper()
	err := pair(p, code)
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("%s: %v", name, err)
	}
	if rest, _ := os.ReadDir(dir); len(rest) != 0 || p.Unlocked() {
		t.Errorf("%s left %v", name, rest)
	}
}

func TestSyncProblems(t *testing.T) {
	w := newWorld(t)
	p, k, _ := w.phone()
	w.must(pair(p, w.qr()))

	w.fake.ExpireAccess() // renewed without anyone noticing
	if s := syncPhone(t, p); s.Error != "" {
		t.Errorf("%+v", s)
	}
	k.offline = true
	if s := syncPhone(t, p); !s.Passing || s.SignedOut || s.LastAt == 0 {
		t.Errorf("%+v", s)
	}
	k.offline = false
	w.fake.Revoke()
	w.fake.Set(func(s *fakegoogle.Server) { s.Deny = true })
	if s := syncPhone(t, p); !s.SignedOut || s.Passing {
		t.Errorf("%+v", s)
	}
	w.must(p.AddKey("Offline", "", "KRSXG5CTMVRXEZLU")) // still usable
	w.fake.Set(func(s *fakegoogle.Server) { s.Deny = false })
	if s := syncPhone(t, p); s.Error != "" {
		t.Errorf("%+v", s)
	}
	w.syncPC()
	w.must(w.pc.Read(func(d *vault.Data) {
		if len(d.Entries) != 2 {
			t.Error("the change made meanwhile was lost")
		}
	}))
}

func TestScanAndEdit(t *testing.T) {
	w := newWorld(t)
	p, _, _ := w.phone()
	w.must(pair(p, w.qr()))
	text, err := p.Scanned(`["otpauth://totp/Contoso:ana?secret=GEZDGNBVGY3TQOJQ&issuer=Contoso"]`)
	w.must(err)
	if !strings.Contains(text, `"issuer":"Contoso"`) {
		t.Fatal(text)
	}
	if _, err := p.Scanned(`["https://example.com"]`); err == nil {
		t.Error("an ordinary QR code was accepted")
	}
	w.must(p.AddScanned(`["0"]`))
	var list []account
	text, _ = p.Accounts()
	w.must(json.Unmarshal([]byte(text), &list))
	id := list[len(list)-1].ID
	base := `{"issuer":"Contoso","account":"ana","icon":"","tags":[],"notes":""}`
	w.must(p.SaveDetails(id, base, `{"issuer":"Contoso","account":"ana","icon":"","tags":["Work"],"notes":"hello"}`))
	if notes, err := p.Notes(id); err != nil || notes != "hello" {
		t.Error(notes, err)
	}
	w.must(p.SetFavorite(id, true))
	w.must(p.Trash(id))
	w.must(p.Restore(id))
	if _, err := p.Notes("nope"); err == nil {
		t.Error("no error for a missing account")
	}
}

func TestReadFrame(t *testing.T) {
	if got := ReadFrame(make([]byte, 100), 10, 10, 10); got != "[]" {
		t.Error(got)
	}
	if got := ReadFrame(make([]byte, 5), 10, 10, 10); got != "[]" { // too short: no crash
		t.Error(got)
	}
}

func look(t *testing.T, p *Phone) (f found) {
	t.Helper()
	text, err := p.Look()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text), &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// Signing in and typing the password of the PC is all it takes.
func TestJoinWithPassword(t *testing.T) {
	w := newWorld(t)
	p, _, dir := w.phone()
	if f := look(t, p); !f.HasData || !f.Password || f.Email != fakegoogle.Email {
		t.Fatalf("%+v", f)
	}
	if err := p.UsePassword("not the password at all"); err == nil || !strings.HasPrefix(err.Error(), "wrong-password|") {
		t.Fatal(err)
	}
	if rest, _ := os.ReadDir(dir); len(rest) != 0 {
		t.Error("a wrong password left", rest)
	}
	w.must(p.UsePassword(pcPassword))
	w.must(p.Create(secret))
	w.must(p.Connect("Pixel"))
	if names(t, p) != "GitHub" {
		t.Error(names(t, p))
	}

	// A new password on the PC replaces the old one.
	const next = "crimson tundra velvet accordion"
	w.must(w.pc.ChangePassword(pcPassword, next))
	w.syncPC()
	other, _, _ := w.phone()
	if err := other.UsePassword(pcPassword); err == nil {
		t.Error("the old password still works")
	}
	w.must(other.UsePassword(next))
}

// A phone without any PC: accounts first, sync later, then a second phone.
func TestPhoneOnItsOwn(t *testing.T) {
	fake := fakegoogle.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	w := &world{t: t, fake: fake, url: server.URL}
	first, _, _ := w.phone()
	w.must(first.Create(secret))
	w.must(first.AddKey("Reddit", "", "GEZDGNBVGY3TQOJQ"))
	if s := syncPhone(t, first); s.On || s.Error != "" {
		t.Fatalf("%+v", s)
	}
	if fake.Requests != 0 {
		t.Error("talked to Google without being asked to")
	}
	if f := look(t, first); f.HasData || f.Password {
		t.Fatalf("%+v", f)
	}
	if err := first.NewPassword("password1234"); err == nil {
		t.Error("a weak password was accepted")
	}
	if err := first.Connect("Pixel"); err == nil {
		t.Error("connected without a password")
	}
	w.must(first.NewPassword(pcPassword))
	w.must(first.Connect("Pixel"))
	if s := syncPhone(t, first); !s.On || !s.Password || s.Error != "" || s.Email != fakegoogle.Email {
		t.Fatalf("%+v", s)
	}
	for _, f := range fake.Files() {
		for _, word := range []string{"Reddit", pcPassword} {
			if bytes.Contains(f.Data, []byte(word)) {
				t.Errorf("Google can read %q", word)
			}
		}
	}

	second, _, _ := w.phone()
	w.must(second.Create(secret))
	w.must(second.AddKey("Discord", "", "KRSXG5CTMVRXEZLU"))
	w.must(second.UsePassword(pcPassword))
	w.must(second.Connect("Tablet"))
	syncPhone(t, first)
	for _, p := range []*Phone{first, second} {
		if n := names(t, p); !strings.Contains(n, "Reddit") || !strings.Contains(n, "Discord") {
			t.Error("not combined:", n)
		}
	}

	// A new password set on the phone, then turning sync off keeps everything.
	const next = "crimson tundra velvet accordion"
	w.must(first.SetPassword(next))
	syncPhone(t, first)
	third, _, _ := w.phone()
	w.must(third.UsePassword(next))
	w.must(first.Disconnect())
	if s := syncPhone(t, first); s.On || !strings.Contains(names(t, first), "Discord") {
		t.Errorf("%+v", s)
	}
}
