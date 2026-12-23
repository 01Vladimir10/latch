package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"latch/internal/otp"
)

// ---- simulated devices, without files or encryption ----

type device struct {
	*Data
	skew time.Duration
}

func (d *device) edit(now time.Time, fn func(*Data)) {
	next := d.clone()
	fn(next)
	stampChanges(d.Data, next, now.Add(d.skew))
	d.Data = next
}

func (d *device) publish() []byte {
	b, err := json.Marshal(snapshot{Name: d.Sync.Name, Entries: d.Entries, Tombstones: d.Sync.Tombstones})
	if err != nil {
		panic(err)
	}
	return b
}

func (d *device) receive(t testing.TB, file []byte) {
	t.Helper()
	var s snapshot
	if err := json.Unmarshal(file, &s); err != nil {
		t.Fatal(err)
	}
	if skipped, err := d.merge(&s); err != nil || skipped != 0 {
		t.Fatalf("skipped %d, %v", skipped, err)
	}
}

func newDevices(n int, rng *rand.Rand) []*device {
	out := make([]*device, n)
	for i := range out {
		out[i] = &device{
			Data: &Data{Sync: &SyncState{Device: newID(), Name: "x"}},
			skew: time.Duration(rng.IntN(7*24*3600)-3*24*3600) * time.Second, // days off
		}
	}
	return out
}

func randomEntry(rng *rand.Rand) Entry {
	e := Entry{ID: newID(), Type: otp.TOTP, Issuer: fmt.Sprint("Service ", rng.IntN(1000)), Secret: randomBytes(20), Algorithm: otp.SHA1, Digits: 6, Period: 30, CreatedAt: 1}
	if rng.IntN(4) == 0 {
		e.Type, e.Period = otp.HOTP, 0
	}
	return e
}

// LATCH_SYNC_SEED explores other histories than the default ones.
func TestDevicesConverge(t *testing.T) {
	histories, first := 3000, 0
	if n, err := strconv.Atoi(os.Getenv("LATCH_SYNC_SEED")); err == nil {
		histories, first = 60_000, n
	}
	const shards = 8
	for shard := range shards {
		t.Run(fmt.Sprint(shard), func(t *testing.T) {
			t.Parallel()
			for seed := first + shard; seed < first+histories; seed += shards {
				checkHistory(t, seed)
			}
		})
	}
}

// checkHistory lets devices edit, publish and receive in random order, then
// brings all of them online and compares.
func checkHistory(t *testing.T, seed int) {
	t.Helper()
	rng := rand.New(rand.NewPCG(uint64(seed), 7))
	devices := newDevices(2+rng.IntN(4), rng)
	now := time.Unix(1_800_000_000, 0)
	var old [][]byte // files that may be delivered late or again
	created, purged, counters := map[string][]byte{}, map[string]bool{}, map[string]uint64{}

	for range 60 {
		now = now.Add(time.Duration(rng.IntN(5000)) * time.Millisecond)
		d := devices[rng.IntN(len(devices))]
		switch op := rng.IntN(12); {
		case op < 3:
			old = append(old, d.publish())
		case op < 6:
			if len(old) > 0 {
				d.receive(t, old[rng.IntN(len(old))])
			}
		case op == 6 || len(d.Entries) == 0:
			e := randomEntry(rng)
			created[e.ID] = bytes.Clone(e.Secret)
			d.edit(now, func(d *Data) { d.Entries = append(d.Entries, e) })
		default:
			i := rng.IntN(len(d.Entries))
			d.edit(now, func(d *Data) {
				e := &d.Entries[i]
				switch {
				case e.DeletedAt != 0 && rng.IntN(2) == 0:
					purged[e.ID] = true
					d.Entries = slices.Delete(d.Entries, i, i+1)
				case e.DeletedAt != 0:
					e.DeletedAt = 0
				case op == 7:
					e.DeletedAt = now.Unix()
				case op == 8 && rng.IntN(2) == 0:
					e.Issuer, e.Account = "", fmt.Sprint("account ", rng.IntN(1000))
				case op == 8:
					e.Issuer, e.Account = fmt.Sprint("service ", rng.IntN(1000)), ""
				case op == 9:
					e.Notes = fmt.Sprint("note ", rng.IntN(1000))
				case op == 10:
					e.Tags = []string{fmt.Sprint("tag ", rng.IntN(5))}
				case e.Type == otp.HOTP:
					e.Counter++
					counters[e.ID] = max(counters[e.ID], e.Counter)
				default:
					e.Favorite = !e.Favorite
				}
			})
		}
	}
	// Everyone comes online: two rounds in random order.
	for range 2 {
		for _, i := range rng.Perm(len(devices)) {
			for _, from := range devices {
				devices[i].receive(t, from.publish())
			}
		}
	}
	want := devices[0].content()
	for _, d := range devices[1:] {
		if got := d.content(); !bytes.Equal(got, want) {
			t.Fatalf("seed %d: devices disagree\n%s\n%s", seed, want, got)
		}
	}
	for id, secret := range created {
		e := devices[0].find(id)
		if e == nil {
			if !purged[id] {
				t.Fatalf("seed %d: an account vanished without being deleted", seed)
			}
			continue
		}
		if !bytes.Equal(e.Secret, secret) || e.Counter != counters[id] || e.Issuer+e.Account == "" {
			t.Fatalf("seed %d: damaged account %+v", seed, e)
		}
	}
}

func pair(t *testing.T) (a, b *device, id string, now time.Time) {
	t.Helper()
	rng := rand.New(rand.NewPCG(1, 1))
	ds := newDevices(2, rng)
	a, b, now = ds[0], ds[1], time.Unix(1_800_000_000, 0)
	a.skew, b.skew = 0, 0
	e := randomEntry(rng)
	a.edit(now, func(d *Data) { d.Entries = append(d.Entries, e) })
	b.receive(t, a.publish())
	return a, b, e.ID, now
}

func exchange(t *testing.T, a, b *device) {
	t.Helper()
	fa, fb := a.publish(), b.publish()
	a.receive(t, fb)
	b.receive(t, fa)
	if !bytes.Equal(a.content(), b.content()) {
		t.Fatalf("devices disagree\n%s\n%s", a.content(), b.content())
	}
}

func TestEditsToDifferentFieldsAreBothKept(t *testing.T) {
	a, b, id, now := pair(t)
	a.edit(now, func(d *Data) { d.find(id).Notes = "recovery codes" })
	b.edit(now.Add(time.Second), func(d *Data) { d.find(id).Favorite = true; d.find(id).Tags = []string{"Work"} })
	exchange(t, a, b)
	if e := a.find(id); e.Notes != "recovery codes" || !e.Favorite || len(e.Tags) != 1 {
		t.Errorf("%+v", e)
	}
}

func TestLatestEditWinsDespiteSlowClock(t *testing.T) {
	a, b, id, now := pair(t)
	b.skew = -24 * time.Hour
	a.edit(now, func(d *Data) { d.find(id).Notes = "first" })
	exchange(t, a, b)
	b.edit(now.Add(time.Minute), func(d *Data) { d.find(id).Notes = "second" }) // b has seen "first"
	exchange(t, a, b)
	if got := a.find(id).Notes; got != "second" {
		t.Errorf("%q won", got)
	}
}

// Someone copies the vault file to a second PC: both now act as one device.
func TestCopiedVaultStillConverges(t *testing.T) {
	a, _, id, now := pair(t)
	b := &device{Data: a.clone()}
	a.edit(now, func(d *Data) { d.find(id).Notes = "one" })
	b.edit(now, func(d *Data) { d.find(id).Notes = "two" })
	exchange(t, a, b)
}

func TestDeletionSpreadsButRestoringWins(t *testing.T) {
	a, b, id, now := pair(t)
	stale := b.publish()
	a.edit(now, func(d *Data) { d.find(id).DeletedAt = now.Unix() })
	trashed := a.publish()
	a.edit(now, func(d *Data) { d.Entries = nil })
	a.receive(t, stale)
	if a.find(id) != nil {
		t.Fatal("an old file brought a deleted account back")
	}
	b.receive(t, trashed)
	restored := &device{Data: b.clone()}
	restored.edit(now, func(d *Data) { d.find(id).DeletedAt = 0 })
	exchange(t, a, b)
	if a.find(id) != nil {
		t.Fatal("the deletion did not spread")
	}
	exchange(t, a, restored)
	if e := a.find(id); e == nil || e.DeletedAt != 0 {
		t.Fatal("restoring on one device must win over deleting for good on another")
	}
}

func TestInvalidDataFromOtherDevicesIsIgnored(t *testing.T) {
	a, _, id, _ := pair(t)
	before := a.content()
	good := a.Entries[0]
	bad := func(change func(*Entry)) Entry { e := good.clone(); e.ID = newID(); change(&e); return e }
	s := &snapshot{Entries: []Entry{
		bad(func(e *Entry) { e.ID = "../../x" }),
		bad(func(e *Entry) { e.Secret = nil }),
		bad(func(e *Entry) { e.Digits = 99 }),
		bad(func(e *Entry) { e.Issuer, e.Account = "", " " }),
		bad(func(e *Entry) { e.DeletedAt = -1 }),
		bad(func(e *Entry) { e.Notes = strings.Repeat("x", maxNotesLen+1) }),
		bad(func(e *Entry) { e.Stamps = map[string]Stamp{"notes": {Time: 1 << 60}} }),
		bad(func(e *Entry) { e.Stamps = map[string]Stamp{"notes": {Time: 1, Device: "x"}} }),
	}, Tombstones: map[string]Tombstone{"x": {}, id: {Stamp: Stamp{Time: -5}}}}
	if n, err := a.merge(s); err != nil || n != 10 {
		t.Errorf("skipped %d, %v", n, err)
	}
	if !bytes.Equal(before, a.content()) {
		t.Error("invalid data was taken over")
	}
}

// ---- real vaults ----

// publishTo stores v's file in files, as a sync round would.
func publishTo(t *testing.T, v *Vault, files map[string][]byte) bool {
	t.Helper()
	name, file, err := v.SyncFile(files)
	must(t, err)
	if file != nil {
		files[name] = file
	}
	return file != nil
}

func syncKey(t *testing.T, v *Vault) []byte {
	t.Helper()
	key, err := v.SyncKey(pw)
	must(t, err)
	return key
}

func names(t *testing.T, v *Vault) string {
	t.Helper()
	var out []string
	for _, e := range entries(t, v) {
		if e.DeletedAt == 0 {
			out = append(out, e.Issuer)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

func TestJoinCombinesBothSides(t *testing.T) {
	pc, phone := newVault(t), newVault(t)
	shared := "0123456789abcdefghij"
	add(t, pc, item("GitHub", shared), item("Google", "google-secret-0123456"))
	other := item("GitHub (phone)", shared)
	other.Details.Notes, other.Details.Tags = "only on the phone", []string{"Phone"}
	add(t, phone, other, item("Steam", "steam-secret-01234567"))
	trashed := add(t, phone, item("Old", "old-secret-0123456789"))
	must(t, phone.Trash(trashed[0]))

	must(t, pc.StartSync("PC"))
	files := map[string][]byte{}
	publishTo(t, pc, files)
	if _, err := phone.JoinSync(randomBytes(32), "Phone", files); !errors.Is(err, ErrNoSyncedData) {
		t.Fatalf("wrong key: %v", err)
	}
	if got := names(t, phone); got != "GitHub (phone),Steam" {
		t.Fatalf("a failed join changed the vault: %s", got)
	}
	r, err := phone.JoinSync(syncKey(t, pc), " My \n Phone ", files)
	must(t, err)
	if len(r.Devices) != 1 || r.Devices[0].Name != "PC" {
		t.Errorf("devices: %+v", r.Devices)
	}
	publishTo(t, phone, files)
	_, err = pc.MergeSync(files)
	must(t, err)
	for _, v := range []*Vault{pc, phone, reopen(t, phone, pw)} {
		if got := names(t, v); got != "GitHub,Google,Steam" {
			t.Errorf("accounts: %s", got)
		}
		for _, e := range entries(t, v) {
			if e.Issuer == "GitHub" && (!strings.Contains(e.Notes, "recovery-note-GitHub") || !strings.Contains(e.Notes, "only on the phone") || strings.Join(e.Tags, ",") != "Work,Phone") {
				t.Errorf("lost details: %q %v", e.Notes, e.Tags)
			}
		}
	}
	if info, _ := phone.SyncInfo(); info.Name != "My Phone" {
		t.Errorf("name %q", info.Name)
	}
}

func TestLeavingAndRejoiningLosesNothing(t *testing.T) {
	pc, phone := newVault(t), newVault(t)
	ids := add(t, pc, item("A", "aaaaaaaaaaaaaaaaaaaa"), item("B", "bbbbbbbbbbbbbbbbbbbb"), item("C", "cccccccccccccccccccc"))
	must(t, pc.StartSync("PC"))
	files := map[string][]byte{}
	publishTo(t, pc, files)
	key := syncKey(t, pc)
	_, err := phone.JoinSync(key, "Phone", files)
	must(t, err)
	must(t, phone.StopSync())
	local := add(t, phone, item("D", "dddddddddddddddddddd"))[0]

	// Meanwhile B is deleted for good on the PC, which the phone never agreed to.
	must(t, pc.Trash(ids[1]))
	must(t, pc.Delete(ids[1]))
	must(t, pc.SetFavorite(ids[0], true))
	publishTo(t, pc, files)
	_, err = phone.JoinSync(key, "Phone", files)
	must(t, err)
	_ = phone.Read(func(d *Data) {
		if _, ok := d.Sync.Tombstones[local]; ok {
			t.Error("joining was recorded as a deletion")
		}
	})
	publishTo(t, phone, files)
	_, err = pc.MergeSync(files)
	must(t, err)
	for _, v := range []*Vault{pc, phone} {
		if got := names(t, v); got != "A,B,C,D" {
			t.Errorf("accounts: %s", got)
		}
		_ = v.Read(func(d *Data) {
			if !d.find(ids[0]).Favorite {
				t.Error("rejoining overwrote a newer edit")
			}
		})
	}
}

func TestSyncSettles(t *testing.T) {
	a, b := newVault(t), newVault(t)
	add(t, a, item("A", "aaaaaaaaaaaaaaaaaaaa"))
	must(t, a.StartSync("A"))
	files := map[string][]byte{}
	publishTo(t, a, files)
	_, err := b.JoinSync(syncKey(t, a), "B", files)
	must(t, err)
	publishTo(t, b, files)
	for range 2 {
		for _, v := range []*Vault{a, b} {
			r, err := v.MergeSync(files)
			must(t, err)
			if r.Changed || publishTo(t, v, files) {
				t.Fatal("devices keep writing although nothing changed")
			}
		}
	}
}

func TestRestoredVaultCatchesUpFromItsOwnFile(t *testing.T) {
	v := newVault(t)
	add(t, v, item("A", "aaaaaaaaaaaaaaaaaaaa"))
	must(t, v.StartSync("PC"))
	old, err := readVaultFile(v.path)
	must(t, err)
	add(t, v, item("B", "bbbbbbbbbbbbbbbbbbbb"))
	files := map[string][]byte{}
	publishTo(t, v, files)
	v.Lock()
	must(t, writeFile(v.path, old))
	v = reopen(t, v, pw)
	_, err = v.MergeSync(files)
	must(t, err)
	if got := names(t, v); got != "A,B" {
		t.Errorf("accounts: %s", got)
	}
}

func TestTrashExpiryAndImportWhileSynced(t *testing.T) {
	v := newVault(t)
	id := add(t, v, item("A", "aaaaaaaaaaaaaaaaaaaa"))[0]
	must(t, v.StartSync("PC"))
	backup := filepath.Join(t.TempDir(), "b.latch")
	must(t, v.WriteBackup(backup, pw))
	must(t, v.Trash(id))
	v.Lock()
	v.now = func() time.Time { return time.Now().Add(TrashRetention + time.Hour) }
	must(t, v.Unlock(pw))
	_ = v.Read(func(d *Data) {
		if _, ok := d.Sync.Tombstones[id]; !ok || len(d.Entries) != 0 {
			t.Error("expired trash must leave a tombstone")
		}
	})
	files := map[string][]byte{}
	publishTo(t, v, files)
	_, err := v.ImportBackup(backup, pw)
	must(t, err)
	_, err = v.MergeSync(files)
	must(t, err)
	if got := names(t, v); got != "A" {
		t.Errorf("an account imported on purpose is gone again: %q", got)
	}
}

func TestBackupHasNoSyncAccess(t *testing.T) {
	v := newVault(t)
	add(t, v, item("A", "aaaaaaaaaaaaaaaaaaaa"))
	must(t, v.StartSync("PC"))
	file, err := v.Export(pw)
	must(t, err)
	_, _, d, err := open(file, pw)
	must(t, err)
	if d.Sync != nil || len(d.Entries) != 1 {
		t.Errorf("%+v", d)
	}
	if info, _ := v.SyncInfo(); !info.On {
		t.Error("exporting turned sync off")
	}
	if _, err := v.SyncKey("not the password"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("sync key without the password: %v", err)
	}
	var key []byte
	_ = v.Read(func(d *Data) { key = d.Sync.Key })
	v.Lock()
	if !bytes.Equal(key, make([]byte, 32)) {
		t.Error("the sync key survives locking")
	}
	if _, err := v.MergeSync(nil); !errors.Is(err, ErrLocked) {
		t.Error(err)
	}
	if _, _, err := v.SyncFile(nil); !errors.Is(err, ErrLocked) {
		t.Error(err)
	}
}

func TestSyncFileProtection(t *testing.T) {
	v := newVault(t)
	add(t, v, item("GitHub", "0123456789abcdefghij"))
	must(t, v.StartSync("My PC"))
	name, file, err := v.SyncFile(nil)
	must(t, err)
	key := syncKey(t, v)
	for _, s := range []string{"GitHub", "0123456789abcdefghij", "MDEyMzQ1Njc4OWFi", "recovery-note", "My PC", "me@example.com"} {
		if bytes.Contains(file, []byte(s)) {
			t.Errorf("%q is readable", s)
		}
	}
	if (len(file)-syncHeader-nonceLen-tagLen)%padBlock != 0 {
		t.Error("the size is not padded")
	}
	if strings.Contains(name, fmt.Sprintf("%x", key[:4])) || !IsSyncFile(name, SyncFilePrefix(key)) || IsSyncFile(name, SyncFilePrefix(randomBytes(32))) {
		t.Errorf("file name %s", name)
	}
	for i := range file {
		if i > 200 && i%97 != 0 {
			continue
		}
		bad := bytes.Clone(file)
		bad[i] ^= 1
		if _, _, err := openSnapshot(key, name, bad); err == nil {
			t.Fatalf("a change at byte %d went unnoticed", i)
		}
	}
	for n := range syncHeader + nonceLen + tagLen + 1 {
		if _, _, err := openSnapshot(key, name, file[:n]); err == nil {
			t.Fatalf("accepted %d bytes", n)
		}
	}
	if _, _, err := openSnapshot(randomBytes(32), name, file); err == nil {
		t.Error("opened with another key")
	}

	// Passing one device's file off as another's, or as damaged, is harmless.
	newer := bytes.Clone(file)
	newer[8] = 2
	impostor := syncFileName(key, newID())
	r, err := v.MergeSync(map[string][]byte{impostor: file, syncFileName(key, newID()): []byte("junk"), syncFileName(key, newID()): newer, name: file})
	must(t, err)
	if r.Damaged != 2 || r.Newer != 1 || r.Changed || len(r.Devices) != 0 {
		t.Errorf("%+v", r)
	}
	if _, f, err := v.SyncFile(map[string][]byte{name: newer}); !errors.Is(err, ErrNewerVersion) || f != nil {
		t.Errorf("would overwrite a newer version's file: %v", err)
	}
	if _, f, err := v.SyncFile(map[string][]byte{name: []byte("junk")}); err != nil || f == nil {
		t.Errorf("must replace its own damaged file: %v", err)
	}
}

func FuzzMerge(f *testing.F) {
	rng := rand.New(rand.NewPCG(3, 3))
	d := newDevices(1, rng)[0]
	d.edit(time.Unix(1, 0), func(d *Data) { d.Entries = append(d.Entries, randomEntry(rng)) })
	f.Add(d.publish())
	f.Add([]byte(`{"entries":[{}],"tombstones":{"":{}}}`))
	f.Fuzz(func(t *testing.T, plain []byte) {
		var s snapshot
		if json.Unmarshal(plain, &s) != nil {
			return
		}
		v := &device{Data: d.clone()}
		if _, err := v.merge(&s); err != nil {
			return
		}
		once := v.content()
		// Whatever was accepted must survive publishing and merging again.
		var again snapshot
		if err := json.Unmarshal(v.publish(), &again); err != nil {
			t.Fatal(err)
		}
		if n, err := v.merge(&again); n != 0 || err != nil || !bytes.Equal(once, v.content()) {
			t.Fatalf("not stable: %d %v\n%s\n%s", n, err, once, v.content())
		}
	})
}

// An editor that was opened before changes arrived must not undo them.
func TestEditKeepsWhatArrivedMeanwhile(t *testing.T) {
	v := newVault(t)
	ids := add(t, v, item("GitHub", "0123456789abcdefghij"))
	base := Details{Issuer: "GitHub", Account: "me", Tags: []string{"a"}, Notes: "old"}
	must(t, v.SetDetails(ids[0], base))
	must(t, v.SetDetails(ids[0], Details{Issuer: "GitHub Inc", Account: "me", Icon: "x", Tags: []string{"a", "b"}, Notes: "old"}))
	next := base
	next.Notes = "new"
	must(t, v.EditDetails(ids[0], base, next))
	_ = v.Read(func(d *Data) {
		e := d.find(ids[0])
		got := Details{Issuer: e.Issuer, Account: e.Account, Icon: e.Icon, Tags: e.Tags, Notes: e.Notes}
		if want := (Details{Issuer: "GitHub Inc", Account: "me", Icon: "x", Tags: []string{"a", "b"}, Notes: "new"}); !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v", got)
		}
	})
	if v.EditDetails(ids[0], Details{Issuer: "GitHub Inc", Account: "me"}, Details{}) == nil {
		t.Error("a nameless account was accepted")
	}
}

func TestSignInStaysOnThisDevice(t *testing.T) {
	v := newVault(t)
	changes := 0
	v.OnChange = func() { changes++ }
	if v.SetSyncAccount(SyncAccount{"me@example.com", "refresh-token"}) != ErrSyncOff {
		t.Error("accepted while sync is off")
	}
	must(t, v.StartSync("PC"))
	must(t, v.SetSyncAccount(SyncAccount{"me@example.com", "refresh-token"}))
	if changes != 2 {
		t.Errorf("%d changes reported", changes)
	}
	name, file, err := v.SyncFile(nil)
	must(t, err)
	if !IsAnySyncFile(name) || IsAnySyncFile("notes.txt") || IsAnySyncFile("a-b.latchsync") {
		t.Error("sync file names")
	}
	key, err := v.SyncKey(pw)
	must(t, err)
	box, err := decrypt(deriveSync(key, "file", keyLen), file[:syncHeader], file[syncHeader:])
	must(t, err)
	if bytes.Contains(box, []byte("refresh-token")) || bytes.Contains(box, []byte("me@example.com")) {
		t.Error("the sign-in is in the sync file")
	}
	backup, err := v.Export(pw)
	must(t, err)
	_, _, data, err := open(backup, pw)
	must(t, err)
	if data.Sync != nil {
		t.Error("the sign-in is in the backup")
	}
	v.Lock()
	must(t, v.Unlock(pw))
	if i, _ := v.SyncInfo(); i.Account != (SyncAccount{"me@example.com", "refresh-token"}) {
		t.Errorf("not remembered: %+v", i)
	}
	must(t, v.SetSyncAccount(SyncAccount{}))
	if i, _ := v.SyncInfo(); !i.On || i.Account.Token != "" {
		t.Errorf("not forgotten: %+v", i)
	}
}
