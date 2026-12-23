package vault

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"latch/internal/otp"
)

const pw = "correct horse battery staple"

// Cheap parameters keep the tests fast; TestDefaultKDF covers the real ones.
var testKDF = kdfParams{Time: 1, Memory: 64, Threads: 1}

func newVault(t *testing.T) *Vault {
	t.Helper()
	v := New(filepath.Join(t.TempDir(), "data", "vault.latch"))
	v.kdf, v.syncKDF = testKDF, testKDF
	if err := v.Create(pw); err != nil {
		t.Fatal(err)
	}
	return v
}

func reopen(t *testing.T, v *Vault, password string) *Vault {
	t.Helper()
	n := New(v.path)
	n.kdf, n.syncKDF = testKDF, testKDF
	if err := n.Unlock(password); err != nil {
		t.Fatal(err)
	}
	return n
}

func item(issuer, secret string) NewEntry {
	return NewEntry{
		Credential: &otp.Credential{Type: otp.TOTP, Secret: []byte(secret), Algorithm: otp.SHA1, Digits: 6, Period: 30},
		Details:    Details{Issuer: issuer, Account: "me@example.com", Tags: []string{"Work"}, Notes: "recovery-note-" + issuer},
	}
}

func add(t *testing.T, v *Vault, items ...NewEntry) []string {
	t.Helper()
	ids, err := v.Add(items...)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func entries(t *testing.T, v *Vault) []Entry {
	t.Helper()
	var out []Entry
	if err := v.Read(func(d *Data) { out = d.clone().Entries }); err != nil {
		t.Fatal(err)
	}
	return out
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestRoundTrip(t *testing.T) {
	v := newVault(t)
	id := add(t, v, item("GitHub", "s3cret-github"))[0]
	must(t, v.SetFavorite(id, true))
	must(t, v.SetSettings(Settings{AutoLockMinutes: 3, ClipboardClearSeconds: 9999, HideCodes: true}))

	n := reopen(t, v, pw)
	e := entries(t, n)
	if len(e) != 1 || e[0].ID != id || string(e[0].Secret) != "s3cret-github" || !e[0].Favorite || e[0].Tags[0] != "Work" {
		t.Fatalf("got %+v", e)
	}
	must(t, n.Read(func(d *Data) {
		if d.Settings.AutoLockMinutes != 3 || d.Settings.ClipboardClearSeconds != 600 || !d.Settings.HideCodes || d.Settings.LockOnSuspend {
			t.Errorf("settings: %+v", d.Settings)
		}
	}))
}

func TestDefaultKDF(t *testing.T) {
	v := New(filepath.Join(t.TempDir(), "vault.latch"))
	must(t, v.Create(pw))
	v.Lock()
	start := time.Now()
	if err := v.Unlock(pw + "x"); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
	t.Logf("one guess costs %v", time.Since(start))
	must(t, v.Unlock(pw))
}

func TestNothingReadableOnDisk(t *testing.T) {
	v := newVault(t)
	add(t, v, item("VerySpecificIssuer", "plaintext-secret"))
	add(t, v, item("Second", "x"))
	for _, p := range []string{v.path, v.previousPath()} {
		b, err := os.ReadFile(p)
		must(t, err)
		for _, s := range []string{"VerySpecificIssuer", "plaintext-secret", "recovery-note", "me@example.com", "entries", "Work", pw} {
			if bytes.Contains(b, []byte(s)) {
				t.Errorf("%s contains %q", filepath.Base(p), s)
			}
		}
	}
}

func TestPaddingHidesSize(t *testing.T) {
	v := newVault(t)
	before, _ := os.Stat(v.path)
	add(t, v, item("A", "1"), item("B", "2"))
	after, _ := os.Stat(v.path)
	if before.Size() != after.Size() {
		t.Errorf("size changed from %d to %d", before.Size(), after.Size())
	}
}

func TestWrongPassword(t *testing.T) {
	v := newVault(t)
	v.Lock()
	for _, bad := range []string{"", "x", pw + " ", strings.ToUpper(pw), strings.Repeat("a", 5000)} {
		if err := v.Unlock(bad); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
	if v.Unlocked() {
		t.Error("vault is open")
	}
}

func TestPasswordNormalisation(t *testing.T) {
	v := New(filepath.Join(t.TempDir(), "vault.latch"))
	v.kdf, v.syncKDF = testKDF, testKDF
	must(t, v.Create("contrase\u00f1a segura")) // precomposed ñ
	v.Lock()
	must(t, v.Unlock("contrasen\u0303a segura")) // n + combining tilde
}

func TestCreateRules(t *testing.T) {
	v := New(filepath.Join(t.TempDir(), "vault.latch"))
	v.kdf, v.syncKDF = testKDF, testKDF
	if v.Create("short") == nil {
		t.Error("short password accepted")
	}
	must(t, v.Create(pw))
	if err := New(v.path).Create(pw); !errors.Is(err, ErrExists) {
		t.Errorf("overwrote an existing vault: %v", err)
	}
	// Also refuse when only the previous version is left.
	must(t, v.SetSettings(DefaultSettings()))
	must(t, os.Remove(v.path))
	if err := New(v.path).Create(pw); !errors.Is(err, ErrExists) {
		t.Errorf("ignored the previous version: %v", err)
	}
}

// Every single byte must be protected, first by the checksum and then, if an
// attacker fixes the checksum, by authentication.
func TestTamperDetection(t *testing.T) {
	v := newVault(t)
	add(t, v, item("GitHub", "secret"))
	file, err := os.ReadFile(v.path)
	must(t, err)
	body := len(file) - checksumLen
	for i := 0; i < len(file); i++ {
		m := bytes.Clone(file)
		m[i] ^= 0x01
		if _, _, _, err := open(m, pw); err == nil {
			t.Fatalf("byte %d: change not detected by checksum", i)
		}
		if i >= body || i >= 11 && i < 20 { // KDF costs are exercised below
			continue
		}
		if i > headerLen+64 && i%37 != 0 { // sample the long uniform ciphertext
			continue
		}
		sum := sha256.Sum256(m[:body])
		copy(m[body:], sum[:])
		if _, _, _, err := open(m, pw); err == nil {
			t.Fatalf("byte %d: forged file accepted", i)
		}
	}
	for _, n := range []int{0, 1, 8, 100, headerLen, len(file) - 1} {
		if _, _, _, err := open(file[:n], pw); err == nil {
			t.Errorf("truncation to %d accepted", n)
		}
	}
}

func TestHostileKDFParameters(t *testing.T) {
	v := newVault(t)
	file, err := os.ReadFile(v.path)
	must(t, err)
	for _, p := range []kdfParams{{0, 64, 1}, {1 << 31, 64, 1}, {1, 1 << 31, 1}, {1, 64, 0}, {1, 1, 4}, {2, 64, 1}, {1, 72, 1}} {
		m := bytes.Clone(file)
		binary.LittleEndian.PutUint32(m[11:], p.Time)
		binary.LittleEndian.PutUint32(m[15:], p.Memory)
		m[19] = p.Threads
		sum := sha256.Sum256(m[:len(m)-checksumLen])
		copy(m[len(m)-checksumLen:], sum[:])
		if _, _, _, err := open(m, pw); err == nil {
			t.Errorf("%+v accepted", p)
		}
	}
}

func TestLockWipes(t *testing.T) {
	v := newVault(t)
	add(t, v, item("GitHub", "wipe-me-please"))
	key, secret := v.key, v.data.Entries[0].Secret
	v.Lock()
	if !bytes.Equal(key, make([]byte, len(key))) || !bytes.Equal(secret, make([]byte, len(secret))) {
		t.Error("key material survived locking")
	}
	if err := v.Read(func(*Data) {}); !errors.Is(err, ErrLocked) {
		t.Error("readable while locked")
	}
	if _, err := v.Add(item("X", "y")); !errors.Is(err, ErrLocked) {
		t.Error("writable while locked")
	}
	if _, err := v.Export(pw); !errors.Is(err, ErrLocked) {
		t.Error("exportable while locked")
	}
}

func TestChangePassword(t *testing.T) {
	v := newVault(t)
	add(t, v, item("GitHub", "secret"))
	oldKey := bytes.Clone(v.key)
	const next = "an entirely new passphrase"
	if err := v.ChangePassword("wrong password!", next); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
	if v.ChangePassword(pw, "short") == nil {
		t.Fatal("weak password accepted")
	}
	must(t, v.ChangePassword(pw, next))
	if bytes.Equal(oldKey, v.key) {
		t.Error("vault key was not rotated")
	}
	add(t, v, item("Later", "still-works"))
	if n := entries(t, reopen(t, v, next)); len(n) != 2 {
		t.Fatalf("lost entries: %+v", n)
	}
	for _, p := range []string{v.path, v.previousPath()} {
		b, err := os.ReadFile(p)
		must(t, err)
		if _, _, _, err := open(b, pw); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("%s still opens with the old password (%v)", filepath.Base(p), err)
		}
	}
}

func TestDamagedFileRecovery(t *testing.T) {
	v := newVault(t)
	add(t, v, item("One", "1"))
	add(t, v, item("Two", "2"))
	v.Lock()
	if v.RestorePrevious() == nil {
		t.Fatal("replaced a healthy vault")
	}
	must(t, os.WriteFile(v.path, []byte("garbage"), 0o600))
	if err := v.Unlock(pw); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v", err)
	}
	if !v.HasPrevious() {
		t.Fatal("no previous version")
	}
	must(t, v.RestorePrevious())
	must(t, v.Unlock(pw))
	if e := entries(t, v); len(e) != 1 || e[0].Issuer != "One" {
		t.Fatalf("got %+v", e)
	}
	if b, _ := os.ReadFile(v.path + ".damaged"); string(b) != "garbage" {
		t.Error("damaged file was not kept")
	}
}

func TestMissingFileOffersPrevious(t *testing.T) {
	v := newVault(t)
	add(t, v, item("One", "1"))
	v.Lock()
	must(t, os.Remove(v.path))
	if err := v.Unlock(pw); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("got %v", err)
	}
	must(t, v.RestorePrevious())
	must(t, v.Unlock(pw))
}

func TestFailedSaveKeepsState(t *testing.T) {
	v := newVault(t)
	id := add(t, v, item("GitHub", "secret"))[0]
	good := v.path
	v.path = filepath.Join(filepath.Dir(good), "missing", "vault.latch") // unwritable
	if v.SetFavorite(id, true) == nil {
		t.Fatal("save should have failed")
	}
	e := entries(t, v)
	if e[0].Favorite || string(e[0].Secret) != "secret" {
		t.Errorf("failed save leaked into memory: %+v", e[0])
	}
	v.path = good
	must(t, v.SetFavorite(id, true))
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(good), "*.tmp"))
	if len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

func TestTrash(t *testing.T) {
	v := newVault(t)
	ids := add(t, v, item("One", "1"), item("Two", "2"))
	if v.Delete(ids[0]) == nil {
		t.Error("deleted an account that was not in the trash")
	}
	must(t, v.Trash(ids[0]))
	must(t, v.Restore(ids[0]))
	must(t, v.Trash(ids[0]))
	must(t, v.Trash(ids[1]))
	must(t, v.Delete(ids[1]))
	if n := entries(t, reopen(t, v, pw)); len(n) != 1 || n[0].DeletedAt == 0 {
		t.Fatalf("got %+v", n)
	}
	later := New(v.path)
	later.now = func() time.Time { return time.Now().Add(TrashRetention + time.Hour) }
	must(t, later.Unlock(pw))
	if n := entries(t, later); len(n) != 0 {
		t.Errorf("expired trash kept: %+v", n)
	}
	if n := entries(t, reopen(t, v, pw)); len(n) != 0 {
		t.Error("purge was not saved")
	}
}

func TestHOTPCounterIsDurable(t *testing.T) {
	v := newVault(t)
	id := add(t, v, NewEntry{
		Credential: &otp.Credential{Type: otp.HOTP, Secret: []byte("12345678901234567890"), Algorithm: otp.SHA1, Digits: 6},
		Details:    Details{Issuer: "Bank"},
	})[0]
	must(t, v.AdvanceCounter(id))
	e := entries(t, reopen(t, v, pw))[0]
	if got := e.Credential().CodeAt(time.Time{}); got != "287082" { // RFC 4226, counter 1
		t.Errorf("got %s", got)
	}
}

func TestBackup(t *testing.T) {
	v := newVault(t)
	ids := add(t, v, item("One", "1"), item("Two", "2"), item("Trashed", "3"))
	must(t, v.Trash(ids[2]))
	file := filepath.Join(t.TempDir(), "backup.latch")
	if err := v.WriteBackup(file, "wrong password!"); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
	if v.WriteBackup(v.path, pw) == nil || v.WriteBackup(strings.ToUpper(v.previousPath()), pw) == nil {
		t.Fatal("backup overwrote the vault")
	}
	must(t, v.WriteBackup(file, pw))
	must(t, v.Read(func(d *Data) {
		if d.LastBackupAt == 0 {
			t.Error("backup time not recorded")
		}
	}))
	a, _ := os.ReadFile(file)
	b, _ := os.ReadFile(v.path)
	if bytes.Equal(a[:headerLen], b[:headerLen]) {
		t.Error("backup shares key material with the vault")
	}

	other := newVault(t)
	add(t, other, item("Two (mine)", "2"))
	if _, err := other.ImportBackup(file, "nope nope nope"); !errors.Is(err, ErrWrongPassword) {
		t.Fatal(err)
	}
	res, err := other.ImportBackup(file, pw)
	must(t, err)
	if res != (ImportResult{Added: 1, Existing: 1}) {
		t.Errorf("got %+v", res)
	}
	res, err = other.ImportBackup(file, pw)
	must(t, err)
	if res != (ImportResult{Added: 0, Existing: 2}) {
		t.Errorf("import is not idempotent: %+v", res)
	}
	if e := entries(t, reopen(t, other, pw)); len(e) != 2 || string(e[1].Secret) != "1" {
		t.Errorf("got %+v", e)
	}
	must(t, os.WriteFile(file, []byte("not a vault"), 0o600))
	if _, err := other.ImportBackup(file, pw); !errors.Is(err, ErrNotVault) {
		t.Errorf("got %v", err)
	}
}

func TestDetailsValidation(t *testing.T) {
	v := newVault(t)
	id := add(t, v, item("One", "1"))[0]
	if v.SetDetails(id, Details{Issuer: "  "}) == nil {
		t.Error("nameless account accepted")
	}
	if v.SetDetails("nope", Details{Issuer: "x"}) != ErrNotFound {
		t.Error("unknown id accepted")
	}
	must(t, v.SetDetails(id, Details{Issuer: " New ", Tags: []string{"a", " A ", "", "b  c"}}))
	if e := entries(t, v)[0]; e.Issuer != "New" || strings.Join(e.Tags, "|") != "a|b c" || string(e.Secret) != "1" {
		t.Errorf("got %+v", e)
	}
}

func TestConcurrentUse(t *testing.T) {
	v := newVault(t)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			if _, err := v.Add(item(fmt.Sprint("svc", i), fmt.Sprint("s", i))); err != nil {
				t.Error(err)
			}
			_ = v.Read(func(d *Data) { _ = d.Entries[0].Credential().CodeAt(time.Now()) })
		})
	}
	wg.Wait()
	if n := entries(t, reopen(t, v, pw)); len(n) != 12 {
		t.Errorf("got %d entries", len(n))
	}
}

func FuzzOpen(f *testing.F) {
	h, k := newHeader(pw, testKDF)
	file, _ := seal(h, k, &Data{})
	f.Add(file)
	f.Add([]byte(magic))
	f.Fuzz(func(t *testing.T, b []byte) {
		if checkFile(b) == nil && !bytes.Equal(b, file) {
			t.Skip()
		}
		_, _, _, _ = open(b, pw)
	})
}
