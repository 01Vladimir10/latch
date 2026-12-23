package vault

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Sync merges the vaults of several devices without a server that could decide
// who is right. Every device publishes its complete state in a file of its own
// and merges what the others published. Merging is commutative and repeatable,
// so the order in which files arrive, and how often, does not matter.
//
//   - Each editable field carries the time of its last change; the latest wins.
//     Editing a note on one device and a tag on another keeps both.
//   - HOTP counters only move forward.
//   - Permanent deletion leaves a tombstone that records which trashing it
//     confirmed. Restoring the account elsewhere after that wins over it: when
//     in doubt, an account is kept.
//
// Settings are not synced; they belong to a device.

var (
	ErrSyncOff      = errors.New("sync is turned off")
	ErrSyncOn       = errors.New("sync is already turned on")
	ErrNoSyncedData = errors.New("no synced accounts were found for this recovery code")
)

// Stamp orders changes across devices: a hybrid logical clock in Unix
// milliseconds, with the device as tie-breaker.
type Stamp struct {
	Time   int64  `json:"t"`
	Device string `json:"d"`
}

func (s Stamp) compare(o Stamp) int {
	return cmp.Or(cmp.Compare(s.Time, o.Time), strings.Compare(s.Device, o.Device))
}

// maxStampTime leaves room for the clock to tick on after any accepted stamp.
const maxStampTime = 1 << 52

// SyncState is part of the encrypted vault while sync is on.
type SyncState struct {
	Key        []byte               `json:"key"` // shared by all devices; the 24 words
	Device     string               `json:"device"`
	Name       string               `json:"name"`
	Clock      int64                `json:"clock"` // latest stamp issued or seen
	Tombstones map[string]Tombstone `json:"tombstones,omitempty"`

	// Key locked with this device's password, for its key file.
	KeyBox []byte `json:"keyBox,omitempty"`

	// The sign-in to the storage. It belongs to this device and is never
	// part of a sync file or a backup.
	Account *SyncAccount `json:"account,omitempty"`
}

// SyncAccount is the account whose storage holds the sync files.
type SyncAccount struct {
	Email string `json:"email"`
	Token string `json:"token"`
}

func (s *SyncState) clone() *SyncState {
	if s == nil {
		return nil
	}
	c := *s
	c.Key = bytes.Clone(s.Key)
	c.KeyBox = bytes.Clone(s.KeyBox)
	c.Tombstones = maps.Clone(s.Tombstones)
	return &c
}

// tick issues a stamp later than every change this device knows of, even if
// its clock is behind.
func (s *SyncState) tick(now time.Time) Stamp {
	s.Clock = max(now.UnixMilli(), s.Clock+1)
	return Stamp{s.Clock, s.Device}
}

// Tombstone stands for a permanently deleted account.
type Tombstone struct {
	Stamp          // the trashing that was made permanent
	Counter uint64 `json:"c,omitempty"` // so that restoring elsewhere cannot repeat HOTP codes
}

func (s *SyncState) bury(id string, t Tombstone) {
	if old, ok := s.Tombstones[id]; ok {
		if old.compare(t.Stamp) > 0 {
			t.Stamp = old.Stamp
		}
		t.Counter = max(t.Counter, old.Counter)
	}
	if s.Tombstones == nil {
		s.Tombstones = map[string]Tombstone{}
	}
	s.Tombstones[id] = t
}

func (e *Entry) tombstone() Tombstone { return Tombstone{e.Stamps[fieldTrash], e.Counter} }

const fieldTrash = "trash"

// syncFields are merged independently. value must tell apart what users would.
var syncFields = []struct {
	name  string
	value func(*Entry) string
	copy  func(dst, src *Entry)
}{
	// One unit: merged separately, both halves could end up empty.
	{"name", func(e *Entry) string { return e.Issuer + "\x00" + e.Account }, func(d, s *Entry) { d.Issuer, d.Account = s.Issuer, s.Account }},
	{"icon", func(e *Entry) string { return e.Icon }, func(d, s *Entry) { d.Icon = s.Icon }},
	{"tags", func(e *Entry) string { return strings.Join(e.Tags, "\x00") }, func(d, s *Entry) { d.Tags = slices.Clone(s.Tags) }},
	{"notes", func(e *Entry) string { return e.Notes }, func(d, s *Entry) { d.Notes = s.Notes }},
	{"favorite", func(e *Entry) string { return strconv.FormatBool(e.Favorite) }, func(d, s *Entry) { d.Favorite = s.Favorite }},
	{fieldTrash, func(e *Entry) string { return strconv.FormatInt(e.DeletedAt, 10) }, func(d, s *Entry) { d.DeletedAt = s.DeletedAt }},
}

func (e *Entry) setStamp(field string, s Stamp) {
	if e.Stamps == nil {
		e.Stamps = map[string]Stamp{}
	}
	e.Stamps[field] = s
}

// stampChanges compares next with prev and dates everything that differs.
// Running it on every save means no edit can be forgotten.
func stampChanges(prev, next *Data, now time.Time) {
	if prev.Sync == nil || next.Sync == nil {
		return // being turned on or off, which is not an edit
	}
	before := make(map[string]*Entry, len(prev.Entries))
	for i := range prev.Entries {
		before[prev.Entries[i].ID] = &prev.Entries[i]
	}
	var stamp Stamp // one per save, issued when first needed
	for i := range next.Entries {
		e := &next.Entries[i]
		old := before[e.ID]
		delete(before, e.ID)
		if old == nil {
			continue // its random ID is stamp enough
		}
		for _, f := range syncFields {
			if f.value(old) != f.value(e) {
				if stamp.Time == 0 {
					stamp = next.Sync.tick(now)
				}
				e.setStamp(f.name, stamp)
			}
		}
	}
	for id, old := range before {
		next.Sync.bury(id, old.tombstone())
	}
}

// snapshot is what a device publishes.
type snapshot struct {
	Name       string               `json:"name"`
	SavedAt    int64                `json:"savedAt"`
	Entries    []Entry              `json:"entries"`
	Tombstones map[string]Tombstone `json:"tombstones,omitempty"`
}

func (s *snapshot) wipe() { (&Data{Entries: s.Entries}).wipe() }

// content is the canonical form of the synced part of d, for comparisons.
func (d *Data) content() []byte {
	var s snapshot
	s.Entries = slices.Clone(d.Entries)
	if d.Sync != nil {
		s.Name, s.Tombstones = d.Sync.Name, d.Sync.Tombstones
	}
	return s.content()
}

func (s snapshot) content() []byte {
	s.SavedAt = 0
	s.Entries = slices.Clone(s.Entries)
	slices.SortFunc(s.Entries, func(a, b Entry) int { return strings.Compare(a.ID, b.ID) })
	b, err := json.Marshal(s)
	if err != nil {
		panic(err) // plain data always marshals
	}
	return b
}

var entryID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (s Stamp) ok() bool {
	return s.Time >= 0 && s.Time <= maxStampTime && (s.Device == "" || entryID.MatchString(s.Device))
}

// checkSynced validates an entry of another device and drops what this version
// does not know.
func (e *Entry) checkSynced() error {
	if !entryID.MatchString(e.ID) || e.DeletedAt < 0 {
		return errors.New("invalid entry")
	}
	if err := e.Credential().Validate(); err != nil {
		return err
	}
	det := Details{Issuer: e.Issuer, Account: e.Account, Icon: e.Icon, Tags: e.Tags, Notes: e.Notes}
	if err := det.clean(); err != nil {
		return err
	}
	var known map[string]Stamp
	for _, f := range syncFields {
		if s, ok := e.Stamps[f.name]; ok {
			if !s.ok() {
				return errors.New("invalid stamp")
			}
			if known == nil {
				known = map[string]Stamp{}
			}
			known[f.name] = s
		}
	}
	e.Stamps = known
	return nil
}

// merge folds another device's state into d. It returns how many entries it
// had to ignore as invalid.
func (d *Data) merge(in *snapshot) (skipped int, err error) {
	index := make(map[string]int, len(d.Entries))
	for i := range d.Entries {
		index[d.Entries[i].ID] = i
	}
	for _, e := range in.Entries {
		if e.checkSynced() != nil {
			skipped++
			continue
		}
		for _, s := range e.Stamps {
			d.Sync.Clock = max(d.Sync.Clock, s.Time)
		}
		if i, ok := index[e.ID]; ok {
			d.Entries[i].merge(&e)
			continue
		}
		index[e.ID] = len(d.Entries)
		d.Entries = append(d.Entries, e.clone())
	}
	for id, s := range in.Tombstones {
		if !entryID.MatchString(id) || !s.ok() {
			skipped++
			continue
		}
		d.Sync.Clock = max(d.Sync.Clock, s.Time)
		d.Sync.bury(id, s)
	}
	d.Entries = slices.DeleteFunc(d.Entries, func(e Entry) bool {
		grave, buried := d.Sync.Tombstones[e.ID]
		if !buried || e.Stamps[fieldTrash].compare(grave.Stamp) > 0 {
			return false
		}
		d.Sync.bury(e.ID, e.tombstone())
		wipe(e.Secret)
		return true
	})
	for i := range d.Entries {
		e := &d.Entries[i]
		e.Counter = max(e.Counter, d.Sync.Tombstones[e.ID].Counter)
	}
	if len(d.Entries) > maxEntries {
		return skipped, errors.New("the vault is full")
	}
	return skipped, nil
}

func (e *Entry) merge(in *Entry) {
	for _, f := range syncFields {
		mine, theirs := e.Stamps[f.name], in.Stamps[f.name]
		// Equal stamps with different values only occur if a vault file was
		// copied to a second device; any fixed rule keeps devices in agreement.
		if c := cmp.Or(theirs.compare(mine), strings.Compare(f.value(in), f.value(e))); c > 0 {
			f.copy(e, in)
			if theirs != (Stamp{}) {
				e.setStamp(f.name, theirs)
			}
		}
	}
	e.Counter = max(e.Counter, in.Counter)
	// The key itself never changes, so a difference is a fault. Again, agree.
	a, b := e.fixed(), in.fixed()
	if bytes.Compare(b, a) > 0 {
		old := e.Secret
		e.Type, e.Secret, e.Algorithm = in.Type, bytes.Clone(in.Secret), in.Algorithm
		e.Digits, e.Period, e.CreatedAt = in.Digits, in.Period, in.CreatedAt
		wipe(old)
	}
	wipe(a)
	wipe(b)
}

func (e *Entry) fixed() []byte {
	b, _ := json.Marshal([]any{e.Type, e.Secret, e.Algorithm, e.Digits, e.Period, e.CreatedAt})
	return b
}

// ---- operations on the open vault ----

const maxDeviceName = 60

func cleanDeviceName(name string) string {
	name = strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ")
	for utf8.RuneCountInString(name) > maxDeviceName {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	if name == "" {
		return "Unnamed device"
	}
	return name
}

func newID() string { return hex.EncodeToString(randomBytes(16)) }

// SyncInfo describes this device's part in sync.
type SyncInfo struct {
	On       bool
	Device   string
	Name     string
	Account  SyncAccount // empty while signed out
	Password bool        // other devices can join with a password of this one
}

// SyncInfo reports whether sync is on.
func (v *Vault) SyncInfo() (SyncInfo, error) {
	var info SyncInfo
	err := v.Read(func(d *Data) {
		if d.Sync != nil {
			info = SyncInfo{On: true, Device: d.Sync.Device, Name: d.Sync.Name, Password: d.Sync.KeyBox != nil}
			if d.Sync.Account != nil {
				info.Account = *d.Sync.Account
			}
		}
	})
	return info, err
}

// StartSync turns sync on with a new random key.
func (v *Vault) StartSync(deviceName string) error {
	return v.update(func(d *Data) error {
		if d.Sync != nil {
			return ErrSyncOn
		}
		d.Sync = &SyncState{Key: randomBytes(keyLen), Device: newID(), Name: cleanDeviceName(deviceName)}
		return nil
	})
}

// SyncKey returns the shared key, for the recovery code and for adding a
// device. It needs the master password.
func (v *Vault) SyncKey(password string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.verify(password); err != nil {
		return nil, err
	}
	if v.data.Sync == nil {
		return nil, ErrSyncOff
	}
	return bytes.Clone(v.data.Sync.Key), nil
}

// SetSyncAccount remembers the sign-in to the storage; an empty account forgets
// it. On phones the system keeps the token, so only the address is stored.
func (v *Vault) SetSyncAccount(a SyncAccount) error {
	return v.update(func(d *Data) error {
		if d.Sync == nil {
			return ErrSyncOff
		}
		d.Sync.Account = nil
		if a != (SyncAccount{}) {
			d.Sync.Account = &a
		}
		return nil
	})
}

// StopSync turns sync off on this device and keeps its accounts.
func (v *Vault) StopSync() error {
	return v.update(func(d *Data) error {
		if d.Sync == nil {
			return ErrSyncOff
		}
		d.forgetSync()
		return nil
	})
}

func (d *Data) forgetSync() {
	if d.Sync != nil {
		wipe(d.Sync.Key)
	}
	d.Sync = nil
	for i := range d.Entries {
		d.Entries[i].Stamps = nil
	}
}

// MergeReport says what came in from other devices.
type MergeReport struct {
	Changed bool         `json:"changed"` // accounts on this device were updated
	Devices []SyncDevice `json:"devices"` // the other devices
	Damaged int          `json:"damaged"` // files that could not be read
	Newer   int          `json:"newer"`   // files that need a newer Latch
	Skipped int          `json:"skipped"` // invalid accounts inside readable files
}

// SyncDevice is another device as it described itself.
type SyncDevice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	SavedAt int64  `json:"savedAt"`
}

// readAll decrypts files. Unreadable ones are counted, not fatal: one bad file
// must not keep the remaining devices from syncing.
func (r *MergeReport) readAll(key []byte, files map[string][]byte, own string) []*snapshot {
	var out []*snapshot
	for name, file := range files {
		device, s, err := openSnapshot(key, name, file)
		switch {
		case errors.Is(err, ErrNewerVersion):
			r.Newer++
		case err != nil:
			r.Damaged++
		default:
			out = append(out, s)
			if device != own {
				r.Devices = append(r.Devices, SyncDevice{ID: device, Name: cleanDeviceName(s.Name), SavedAt: s.SavedAt})
			}
		}
	}
	slices.SortFunc(r.Devices, func(a, b SyncDevice) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// MergeSync folds in the files of all devices, given by name. This device's
// own file belongs in there too: it may hold changes from before a restore.
func (v *Vault) MergeSync(files map[string][]byte) (MergeReport, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var r MergeReport
	if v.data == nil {
		return r, ErrLocked
	}
	if v.data.Sync == nil {
		return r, ErrSyncOff
	}
	next := v.data.clone()
	var failed error
	for _, s := range r.readAll(next.Sync.Key, files, next.Sync.Device) {
		if failed == nil {
			var n int
			n, failed = next.merge(s)
			r.Skipped += n
		}
		s.wipe()
	}
	if failed != nil {
		next.wipe()
		return r, failed
	}
	before, after := v.data.content(), next.content()
	defer wipe(before)
	defer wipe(after)
	if bytes.Equal(before, after) {
		next.wipe()
		return r, nil
	}
	r.Changed = true
	return r, v.commit(next)
}

// JoinSync turns sync on with the key of another device and combines the
// accounts of both. Nothing on either side is dropped.
func (v *Vault) JoinSync(key []byte, deviceName string, files map[string][]byte) (MergeReport, error) {
	var r MergeReport
	if len(key) != keyLen {
		return r, errors.New("that sync key is not valid")
	}
	err := v.update(func(d *Data) error {
		r = MergeReport{}
		if d.Sync != nil {
			return ErrSyncOn
		}
		remote := &Data{Sync: &SyncState{Key: bytes.Clone(key), Device: newID(), Name: cleanDeviceName(deviceName)}}
		joined := false
		defer func() {
			if !joined {
				remote.wipe()
			}
		}()
		found := r.readAll(key, files, "")
		for _, s := range found {
			n, err := remote.merge(s)
			s.wipe()
			r.Skipped += n
			if err != nil {
				return err
			}
		}
		if len(found) == 0 {
			if r.Newer > 0 {
				return ErrNewerVersion
			}
			return ErrNoSyncedData
		}
		stamp := remote.Sync.tick(v.now())
		for _, local := range d.Entries {
			if local.DeletedAt == 0 && remote.absorb(&local, stamp) {
				continue
			}
			// A new ID: the old one may have been deleted for good elsewhere
			// while this device was not part of sync.
			e := local.clone()
			e.ID, e.Stamps = newID(), nil
			remote.Entries = append(remote.Entries, e)
		}
		if len(remote.Entries) > maxEntries {
			return errors.New("the vault is full")
		}
		for i := range d.Entries {
			wipe(d.Entries[i].Secret)
		}
		d.Entries, d.Sync, joined = remote.Entries, remote.Sync, true
		r.Changed = true
		return nil
	})
	return r, err
}

// absorb combines a local account with a synced one that has the same key, and
// reports whether there was one. Synced values win, but nothing the user wrote
// is lost.
func (d *Data) absorb(local *Entry, stamp Stamp) bool {
	i := slices.IndexFunc(d.Entries, func(e Entry) bool { return e.DeletedAt == 0 && e.sameCredential(local.Credential()) })
	if i < 0 {
		return false
	}
	old := &d.Entries[i]
	e := old.clone()
	e.Issuer = cmp.Or(e.Issuer, local.Issuer)
	e.Account = cmp.Or(e.Account, local.Account)
	e.Icon = cmp.Or(e.Icon, local.Icon)
	e.Favorite = e.Favorite || local.Favorite
	e.Counter = max(e.Counter, local.Counter)
	if mine := strings.TrimSpace(local.Notes); mine != "" && !strings.Contains(e.Notes, mine) {
		e.Notes = strings.TrimSpace(e.Notes + "\n\n" + mine)
	}
	det := Details{Issuer: e.Issuer, Account: e.Account, Icon: e.Icon, Tags: append(slices.Clone(e.Tags), local.Tags...), Notes: e.Notes}
	if det.clean() != nil {
		wipe(e.Secret)
		return false // too much for one account: keep both
	}
	e.Tags = det.Tags
	for _, f := range syncFields {
		if f.value(old) != f.value(&e) {
			e.setStamp(f.name, stamp)
		}
	}
	wipe(old.Secret)
	*old = e
	return true
}

// SyncFile returns this device's file for publishing, given all files currently
// published. It is nil if the published one already says the same.
func (v *Vault) SyncFile(published map[string][]byte) (name string, file []byte, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.data == nil {
		return "", nil, ErrLocked
	}
	st := v.data.Sync
	if st == nil {
		return "", nil, ErrSyncOff
	}
	name = syncFileName(st.Key, st.Device)
	if current, ok := published[name]; ok {
		_, s, err := openSnapshot(st.Key, name, current)
		if errors.Is(err, ErrNewerVersion) {
			return name, nil, err // never overwrite what we cannot read
		}
		if err == nil {
			defer s.wipe()
			theirs, mine := s.content(), v.data.content()
			defer wipe(theirs)
			defer wipe(mine)
			if bytes.Equal(theirs, mine) {
				return name, nil, nil
			}
		}
	}
	file, err = sealSnapshot(st.Key, st.Device, &snapshot{
		Name: st.Name, SavedAt: v.now().Unix(), Entries: v.data.Entries, Tombstones: st.Tombstones,
	})
	return name, file, err
}
