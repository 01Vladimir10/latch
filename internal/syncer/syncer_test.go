package syncer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"latch/internal/otp"
	"latch/internal/vault"
	"latch/internal/words"
)

const pw = "correct horse battery staple"

var errOffline = errors.New("offline")

// cloud is an unreliable store.
type cloud struct {
	mu     sync.Mutex
	files  map[string][]byte
	writes int
	fail   func() bool // nil: never
}

func (c *cloud) try() error {
	if c.fail != nil && c.fail() {
		return errOffline
	}
	return nil
}

func (c *cloud) List(context.Context) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append(slices.Collect(maps.Keys(c.files)), "unrelated.txt", "removed-meanwhile"), c.try()
}

func (c *cloud) Read(_ context.Context, name string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.try(); err != nil {
		return nil, err
	}
	b, ok := c.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return bytes.Clone(b), nil
}

func (c *cloud) Write(_ context.Context, name string, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.try(); err != nil {
		return err
	}
	c.files[name] = bytes.Clone(data)
	c.writes++
	return c.try() // may also fail after the file was stored
}

func newVault(t *testing.T) *vault.Vault {
	t.Helper()
	v := vault.New(filepath.Join(t.TempDir(), "vault.latch"))
	if err := v.Create(pw); err != nil {
		t.Fatal(err)
	}
	return v
}

func add(v *vault.Vault, name string) error {
	secret := (name + strings.Repeat("-", 20))[:20]
	_, err := v.Add(vault.NewEntry{
		Credential: &otp.Credential{Type: otp.TOTP, Secret: []byte(secret), Algorithm: otp.SHA1, Digits: 6, Period: 30},
		Details:    vault.Details{Issuer: name},
	})
	return err
}

func accounts(v *vault.Vault) string {
	var out []string
	_ = v.Read(func(d *vault.Data) {
		for _, e := range d.Entries {
			out = append(out, e.Issuer)
		}
	})
	slices.Sort(out)
	return strings.Join(out, ",")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// The whole story: set up a PC, write down 24 words, lose everything, type the
// words into a new device.
func TestRecoveryWithWords(t *testing.T) {
	ctx, c := context.Background(), &cloud{files: map[string][]byte{}}
	pc := newVault(t)
	must(t, add(pc, "GitHub"))
	must(t, pc.StartSync("PC"))
	if r, err := Sync(ctx, pc, c); err != nil || !r.Published {
		t.Fatalf("%+v %v", r, err)
	}
	key, err := pc.SyncKey(pw)
	must(t, err)
	code, err := words.Encode(key)
	must(t, err)

	phone := newVault(t)
	typed, err := words.Decode(strings.Join(code, "  "))
	must(t, err)
	r, err := Join(ctx, phone, c, typed, "Phone")
	must(t, err)
	if accounts(phone) != "GitHub" || !r.Published || len(r.Devices) != 1 {
		t.Fatalf("%s %+v", accounts(phone), r)
	}
	must(t, add(phone, "Steam"))
	_, err = Sync(ctx, phone, c)
	must(t, err)
	_, err = Sync(ctx, pc, c)
	must(t, err)
	if accounts(pc) != "GitHub,Steam" {
		t.Errorf("pc has %s", accounts(pc))
	}
	for _, v := range []*vault.Vault{phone, pc, phone} {
		_, err = Sync(ctx, v, c)
		must(t, err)
	}
	before := c.writes
	for _, v := range []*vault.Vault{phone, pc} {
		if r, err := Sync(ctx, v, c); err != nil || r.Published || r.Changed {
			t.Errorf("not settled: %+v %v", r, err)
		}
	}
	if c.writes != before {
		t.Error("wrote although nothing changed")
	}
}

func TestUnreliableNetworkAndParallelUse(t *testing.T) {
	ctx, c := context.Background(), &cloud{files: map[string][]byte{}}
	vaults := []*vault.Vault{newVault(t), newVault(t), newVault(t)}
	must(t, vaults[0].StartSync("0"))
	_, err := Sync(ctx, vaults[0], c)
	must(t, err)
	key, err := vaults[0].SyncKey(pw)
	must(t, err)
	for i, v := range vaults[1:] {
		_, err := Join(ctx, v, c, key, fmt.Sprint(i+1))
		must(t, err)
	}
	c.fail = func() bool { return rand.IntN(4) == 0 }
	var wg sync.WaitGroup
	var want []string
	for i, v := range vaults {
		for n := range 8 {
			want = append(want, fmt.Sprintf("d%d-%d", i, n))
		}
		wg.Go(func() {
			for n := range 8 {
				if err := add(v, fmt.Sprintf("d%d-%d", i, n)); err != nil {
					t.Error(err)
				}
				if _, err := Sync(ctx, v, c); err != nil && !errors.Is(err, errOffline) {
					t.Error(err)
				}
			}
		})
		wg.Go(func() { // the same device syncing twice at once
			for range 8 {
				if _, err := Sync(ctx, v, c); err != nil && !errors.Is(err, errOffline) {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	c.fail = nil
	for range 2 {
		for _, v := range vaults {
			_, err := Sync(ctx, v, c)
			must(t, err)
		}
	}
	slices.Sort(want)
	for i, v := range vaults {
		if got := accounts(v); got != strings.Join(want, ",") {
			t.Errorf("device %d has %s", i, got)
		}
	}
}

func TestLockedOrOff(t *testing.T) {
	c := &cloud{files: map[string][]byte{}}
	v := newVault(t)
	if _, err := Sync(context.Background(), v, c); !errors.Is(err, vault.ErrSyncOff) {
		t.Error(err)
	}
	must(t, v.StartSync("PC"))
	v.Lock()
	if _, err := Sync(context.Background(), v, c); !errors.Is(err, vault.ErrLocked) {
		t.Error(err)
	}
	if c.writes != 0 {
		t.Error("a locked vault was published")
	}
}
