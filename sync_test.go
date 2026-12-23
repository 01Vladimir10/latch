package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"latch/internal/gdrive"
	"latch/internal/gdrive/fakegoogle"
	"latch/internal/otp"
	"latch/internal/vault"
	"latch/internal/words"
)

const testPassword = "violet anchor monsoon ledger"

func visit(address string) error {
	res, err := http.Get(address)
	if err == nil {
		_, err = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	return err
}

type testDevice struct {
	*cloudSync
	t      *testing.T
	mu     sync.Mutex
	events []string
}

func newDevice(t *testing.T, server *httptest.Server) *testDevice {
	t.Helper()
	d := &testDevice{t: t}
	v := vault.New(filepath.Join(t.TempDir(), "vault.latch"))
	d.cloudSync = newCloudSync(v, gdrive.NewAt(server.URL, fakegoogle.ClientID, fakegoogle.ClientSecret), func(e string) {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.events = append(d.events, e)
	})
	d.must(v.Create(testPassword))
	d.begin()
	t.Cleanup(d.end)
	return d
}

func (d *testDevice) must(err error) {
	d.t.Helper()
	if err != nil {
		d.t.Fatal(err)
	}
}

func (d *testDevice) add(name string) string {
	d.t.Helper()
	ids, err := d.vault.Add(vault.NewEntry{
		Credential: &otp.Credential{Type: otp.TOTP, Secret: []byte((name + strings.Repeat("-", 20))[:20]), Algorithm: otp.SHA1, Digits: 6, Period: 30},
		Details:    vault.Details{Issuer: name},
	})
	d.must(err)
	return ids[0]
}

func (d *testDevice) names() string {
	var out []string
	_ = d.vault.Read(func(data *vault.Data) {
		for _, e := range data.Entries {
			out = append(out, e.Issuer)
		}
	})
	slices.Sort(out)
	return strings.Join(out, ",")
}

func (d *testDevice) get() SyncStatus {
	d.t.Helper()
	s, err := d.status()
	d.must(err)
	return s
}

func (d *testDevice) wait(what string, ok func() bool) {
	d.t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			d.t.Fatalf("timed out: %s; accounts %q, status %+v", what, d.names(), d.get())
		}
	}
}

func (d *testDevice) now() error {
	session, err := d.current()
	d.must(err)
	return d.run(session)
}

func (d *testDevice) code() string {
	d.t.Helper()
	key, err := d.vault.SyncKey(testPassword)
	d.must(err)
	w, err := words.Encode(key)
	d.must(err)
	return strings.Join(w, " ")
}

func fakeGoogle(t *testing.T) (*fakegoogle.Server, *httptest.Server) {
	fake := fakegoogle.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, server
}

func TestTwoDevices(t *testing.T) {
	fake, server := fakeGoogle(t)
	pc, laptop := newDevice(t, server), newDevice(t, server)
	pc.add("GitHub")
	laptop.add("Work VPN")

	if s := pc.get(); !s.Available || s.On {
		t.Fatalf("%+v", s)
	}
	if err := pc.start(testPassword); err == nil {
		t.Fatal("started without signing in")
	}
	c, err := pc.connect(visit)
	if err != nil || c != (Connection{Email: fakegoogle.Email}) {
		t.Fatalf("%+v %v", c, err)
	}
	pc.must(pc.start(testPassword))
	pc.wait("first upload", func() bool { return len(fake.Files()) == 2 && pc.get().LastAt != 0 })

	c, err = laptop.connect(visit)
	if err != nil || !c.HasData || !c.Password {
		t.Fatalf("%+v %v", c, err)
	}
	if err := laptop.join("abandon " + pc.code()); err == nil {
		t.Error("25 words were accepted")
	}
	wrong, _ := words.Encode(make([]byte, 32))
	if err := laptop.join(strings.Join(wrong, " ")); !errors.Is(err, vault.ErrNoSyncedData) || laptop.get().On {
		t.Errorf("wrong code: %v", err)
	}
	laptop.must(laptop.join(pc.code()))
	if laptop.names() != "GitHub,Work VPN" {
		t.Errorf("laptop has %q", laptop.names())
	}
	pc.must(pc.now())
	if pc.names() != "GitHub,Work VPN" || len(pc.get().Devices) != 1 {
		t.Errorf("pc has %q, %+v", pc.names(), pc.get())
	}

	// From here on without anybody asking for it.
	id := pc.add("Discord")
	pc.wait("automatic upload", func() bool {
		laptop.must(laptop.now())
		return laptop.names() == "Discord,GitHub,Work VPN"
	})
	laptop.must(laptop.vault.Trash(id))
	laptop.must(laptop.vault.Delete(id))
	laptop.must(laptop.now())
	pc.must(pc.now())
	if pc.names() != "GitHub,Work VPN" {
		t.Errorf("deletion did not arrive: %q", pc.names())
	}
	pc.mu.Lock()
	if !slices.Contains(pc.events, "vault:changed") || !slices.Contains(pc.events, "sync:status") {
		t.Errorf("events: %v", pc.events)
	}
	pc.mu.Unlock()

	for _, f := range fake.Files() {
		if !(vault.IsAnySyncFile(f.Name) || vault.IsKeyFile(f.Name)) || strings.Contains(string(f.Data), "GitHub") {
			t.Errorf("Google can see %s", f.Name)
		}
	}

	// Leaving keeps the accounts and must not sign the others out.
	laptop.must(laptop.turnOff())
	if s := laptop.get(); s.On || laptop.names() != "GitHub,Work VPN" {
		t.Errorf("%+v %q", s, laptop.names())
	}
	pc.must(pc.now())
}

func TestSyncProblems(t *testing.T) {
	fake, server := fakeGoogle(t)
	pc := newDevice(t, server)
	_, err := pc.connect(visit)
	pc.must(err)
	pc.must(pc.start(testPassword))
	pc.wait("first upload", func() bool { return pc.get().LastAt != 0 })

	fake.Set(func(s *fakegoogle.Server) { s.Status = 503 })
	if err := pc.now(); !errors.Is(err, gdrive.ErrBusy) {
		t.Error(err)
	}
	if s := pc.get(); s.Error != sentence(gdrive.ErrBusy) || s.NeedsSignIn || s.Attention {
		t.Errorf("busy: %+v", s)
	}
	fake.Set(func(s *fakegoogle.Server) { s.Status = 0 })
	pc.must(pc.now())
	if s := pc.get(); s.Error != "" {
		t.Errorf("recovered: %+v", s)
	}

	// Access withdrawn at Google; signing in again is all it takes.
	fake.Revoke()
	if err := pc.now(); !errors.Is(err, gdrive.ErrSignedOut) {
		t.Error(err)
	}
	if s := pc.get(); !s.NeedsSignIn || !s.Attention || !s.On {
		t.Errorf("revoked: %+v", s)
	}
	c, err := pc.connect(visit)
	if err != nil || !c.Resumed {
		t.Fatalf("%+v %v", c, err)
	}
	pc.wait("sync after signing in", func() bool { s := pc.get(); return !s.NeedsSignIn && s.Error == "" })

	// The hidden data was deleted in Google Drive: this device restores it.
	fake.Empty()
	pc.must(pc.now())
	if len(fake.Files()) != 2 { // the accounts and the key for its password
		t.Errorf("%d files", len(fake.Files()))
	}
}

func TestSyncStopsWhenLocked(t *testing.T) {
	fake, server := fakeGoogle(t)
	pc := newDevice(t, server)
	_, err := pc.connect(visit)
	pc.must(err)
	pc.must(pc.start(testPassword))
	pc.wait("first upload", func() bool { return pc.get().LastAt != 0 })
	time.Sleep(syncSettle + 500*time.Millisecond) // the change that turning on was

	lock := func() { pc.end(); pc.vault.Lock() }
	lock()
	pc.cloudSync.mu.Lock()
	if pc.drive != nil || pc.pending != nil || pc.session != nil {
		t.Error("the sign-in survives locking")
	}
	pc.cloudSync.mu.Unlock()
	var before int
	fake.Set(func(s *fakegoogle.Server) { before = s.Requests })
	pc.freshen()
	pc.soon()
	time.Sleep(syncSettle + 500*time.Millisecond)
	fake.Set(func(s *fakegoogle.Server) {
		if s.Requests != before {
			t.Error("a locked vault synced")
		}
	})
	for _, err := range []error{func() error { _, err := pc.connect(visit); return err }(), pc.join(strings.Repeat("abandon ", 23) + "art"), pc.turnOff()} {
		if !errors.Is(err, vault.ErrLocked) {
			t.Errorf("locked: %v", err)
		}
	}

	// Unlocking picks everything up again.
	pc.must(pc.vault.Unlock(testPassword))
	pc.begin()
	pc.wait("sync after unlocking", func() bool { return pc.get().LastAt != 0 })

	// Locking while the browser is open ends the sign-in.
	pc.must(pc.turnOff())
	done := make(chan error)
	go func() {
		_, err := pc.connect(func(string) error { lock(); return nil })
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, gdrive.ErrCancelled) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the browser")
	}
}

func TestOnlyLatestSignInCounts(t *testing.T) {
	_, server := fakeGoogle(t)
	pc := newDevice(t, server)
	waiting, first := make(chan struct{}), make(chan error)
	go func() {
		_, err := pc.connect(func(string) error { close(waiting); return nil })
		first <- err
	}()
	<-waiting
	_, err := pc.connect(visit)
	pc.must(err)
	if err := <-first; !errors.Is(err, gdrive.ErrCancelled) {
		t.Error(err)
	}
	pc.disconnect()
	if err := pc.start(testPassword); err == nil || pc.get().On {
		t.Error("an abandoned sign-in was used")
	}
}

// Turning sync off must not wait for a network that hangs.
func TestTurnOffWhileStuck(t *testing.T) {
	_, server := fakeGoogle(t)
	pc := newDevice(t, server)
	_, err := pc.connect(visit)
	pc.must(err)
	pc.must(pc.start(testPassword))
	pc.wait("first upload", func() bool { return pc.get().LastAt != 0 })
	reached, release := make(chan struct{}, 9), make(chan struct{})
	stuck := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached <- struct{}{}; <-release }))
	defer stuck.Close()
	defer close(release)
	pc.cloudSync.mu.Lock()
	pc.google = gdrive.NewAt(stuck.URL, "id", "secret")
	pc.drive = nil
	pc.cloudSync.mu.Unlock()
	go func() { _ = pc.now() }()
	<-reached
	start := time.Now()
	pc.must(pc.turnOff())
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestSyncPause(t *testing.T) {
	last := time.Duration(0)
	for n := 1; n < 100; n++ {
		p := syncPause(n)
		if p < last || p < 30*time.Second || p > 15*time.Minute {
			t.Fatalf("%d failures: %v", n, p)
		}
		last = p
	}
}

func TestNoGoogleInThisBuild(t *testing.T) {
	s := newCloudSync(vault.New(filepath.Join(t.TempDir(), "v")), nil, func(string) {})
	s.begin()
	if _, err := s.connect(visit); !errors.Is(err, errNoGoogle) {
		t.Error(err)
	}
}

func TestRecoveryFile(t *testing.T) {
	key := make([]byte, words.KeyLen)
	for i := range key {
		key[i] = byte(i * 7)
	}
	list, err := words.Encode(key)
	if err != nil {
		t.Fatal(err)
	}
	code, err := tidyCode("  " + strings.ToUpper(strings.Join(list, "\n")))
	if err != nil || code != strings.Join(list, " ") {
		t.Fatalf("%q, %v", code, err)
	}
	if _, err := tidyCode(strings.Join(list[1:], " ")); err == nil {
		t.Error("23 words were accepted")
	}
	text := recoveryFile(code, time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))
	if strings.Count(text, "\n") != strings.Count(text, "\r\n") || !strings.Contains(text, "Saved 23 December 2026\r\n") {
		t.Errorf("%q", text)
	}
	// The code has a line of its own, so it can be selected and pasted.
	if !slices.Contains(strings.Split(text, "\r\n"), code) {
		t.Error("the code is not on its own line")
	}
}

// The master password of one device is enough to connect another.
func TestJoinWithPassword(t *testing.T) {
	fake, server := fakeGoogle(t)
	pc, laptop := newDevice(t, server), newDevice(t, server)
	pc.add("GitHub")
	_, err := pc.connect(visit)
	pc.must(err)
	pc.must(pc.start(testPassword))
	pc.wait("first upload", func() bool { return len(fake.Files()) == 2 })
	_, err = laptop.connect(visit)
	laptop.must(err)
	if err := laptop.joinWithPassword("something else entirely"); !errors.Is(err, vault.ErrWrongPassword) || laptop.get().On {
		t.Fatal(err)
	}
	laptop.must(laptop.joinWithPassword(testPassword))
	if laptop.names() != "GitHub" {
		t.Error(laptop.names())
	}
}

// Devices from before passwords could be used offer theirs when next unlocked.
func TestOfferPassword(t *testing.T) {
	fake, server := fakeGoogle(t)
	pc := newDevice(t, server)
	pc.offerPassword(testPassword) // sync is off
	_, err := pc.connect(visit)
	pc.must(err)
	pc.must(pc.vault.StartSync("pc"))
	pc.offerPassword(testPassword)
	pc.wait("key", func() bool { info, _ := pc.vault.SyncInfo(); return info.Password })
	_, file, err := pc.vault.KeyFile()
	pc.must(err)
	pc.offerPassword("another password altogether") // keeps what is there
	time.Sleep(50 * time.Millisecond)
	if _, again, _ := pc.vault.KeyFile(); string(again) != string(file) {
		t.Error("the key was replaced")
	}
	_ = fake
}
