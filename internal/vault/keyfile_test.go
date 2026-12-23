package vault

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestKeyFile(t *testing.T) {
	key, device := randomBytes(keyLen), newID()
	name := keyFileName(key, device)
	file, err := sealKey(key, device, pw, testKDF)
	if err != nil || len(file) != keyFileLen {
		t.Fatal(len(file), err)
	}
	if !IsKeyFile(name) || IsAnySyncFile(name) || IsKeyFile(syncFileName(key, device)) {
		t.Error("key files and sync files are confused")
	}
	got, err := OpenKeyFile(name, file, pw)
	if err != nil || !bytes.Equal(got, key) {
		t.Fatal(err)
	}
	if _, err := OpenKeyFile(name, file, pw+"x"); !errors.Is(err, ErrWrongPassword) {
		t.Error(err)
	}
	// Every byte matters.
	for i := range file {
		bad := bytes.Clone(file)
		bad[i] ^= 1
		if i >= keyKDFAt+4 && i < keyKDFAt+8 {
			continue // a different memory cost: refused as below or a wrong key
		}
		if _, err := OpenKeyFile(name, bad, pw); err == nil {
			t.Fatalf("byte %d can be changed", i)
		}
	}
	for n := range file {
		if _, err := OpenKeyFile(name, file[:n], pw); err == nil {
			t.Fatalf("%d bytes were enough", n)
		}
	}
	// Not under another device's name, nor for another key.
	for _, other := range []string{keyFileName(key, newID()), keyFileName(randomBytes(keyLen), device)} {
		if _, err := OpenKeyFile(other, file, pw); !errors.Is(err, ErrCorrupt) {
			t.Error(err)
		}
	}
	// A hostile file must not exhaust the phone's memory.
	greedy := bytes.Clone(file)
	copy(greedy[keyKDFAt+4:], []byte{0, 0, 0x20, 0}) // 2 GiB
	if _, err := OpenKeyFile(name, greedy, pw); !errors.Is(err, ErrCorrupt) {
		t.Error(err)
	}
}

func TestSyncPassword(t *testing.T) {
	v := newVault(t)
	if err := v.SetSyncPassword(pw); !errors.Is(err, ErrSyncOff) {
		t.Fatal(err)
	}
	must(t, v.StartSync("PC"))
	if _, file, err := v.KeyFile(); err != nil || file != nil {
		t.Fatal("a key file without a password", err)
	}
	must(t, v.SetSyncPassword(pw))
	name, file, err := v.KeyFile()
	must(t, err)
	key, err := v.SyncKey(pw)
	must(t, err)
	if got, err := OpenKeyFile(name, file, pw); err != nil || !bytes.Equal(got, key) {
		t.Fatal(err)
	}

	changed := 0
	v.OnChange = func() { changed++ }
	next := strings.ToUpper(pw) + "!"
	must(t, v.ChangePassword(pw, next))
	if changed != 1 {
		t.Error("the new key file would not be uploaded")
	}
	name, file, err = v.KeyFile()
	must(t, err)
	if _, err := OpenKeyFile(name, file, pw); !errors.Is(err, ErrWrongPassword) {
		t.Error("the old password still opens it", err)
	}
	if got, err := OpenKeyFile(name, file, next); err != nil || !bytes.Equal(got, key) {
		t.Error(err)
	}
	v.Lock()
	must(t, v.Unlock(next))
	if _, again, err := v.KeyFile(); err != nil || !bytes.Equal(again, file) {
		t.Error("the key file was not stored", err)
	}
}
