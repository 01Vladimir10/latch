package vault

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"latch/internal/otp"
)

const (
	// TrashRetention is how long deleted accounts can be restored.
	TrashRetention = 30 * 24 * time.Hour

	maxNotesLen = 20_000
	maxTags     = 20
	maxTagLen   = 40
	maxIconLen  = 64
	maxEntries  = 10_000
)

// Entry is one stored account. Times are Unix seconds.
type Entry struct {
	ID        string        `json:"id"`
	Type      otp.Type      `json:"type"`
	Issuer    string        `json:"issuer"`
	Account   string        `json:"account"`
	Secret    []byte        `json:"secret"`
	Algorithm otp.Algorithm `json:"algorithm"`
	Digits    int           `json:"digits"`
	Period    int           `json:"period,omitempty"`
	Counter   uint64        `json:"counter,omitempty"`
	Icon      string        `json:"icon,omitempty"`
	Tags      []string      `json:"tags,omitempty"`
	Notes     string        `json:"notes,omitempty"`
	Favorite  bool          `json:"favorite,omitempty"`
	CreatedAt int64         `json:"createdAt"`
	DeletedAt int64         `json:"deletedAt,omitempty"`

	Stamps map[string]Stamp `json:"stamps,omitempty"` // last change per field, while synced
}

// Credential returns the entry's OTP parameters. The secret is shared, not
// copied.
func (e *Entry) Credential() *otp.Credential {
	return &otp.Credential{
		Type: e.Type, Issuer: e.Issuer, Account: e.Account, Secret: e.Secret,
		Algorithm: e.Algorithm, Digits: e.Digits, Period: e.Period, Counter: e.Counter,
	}
}

// sameCredential reports whether both would produce the same codes.
func (e *Entry) sameCredential(c *otp.Credential) bool {
	return e.Type == c.Type && e.Algorithm == c.Algorithm && e.Digits == c.Digits &&
		e.Period == c.Period && bytes.Equal(e.Secret, c.Secret)
}

// Settings are kept inside the encrypted vault so that other software cannot
// silently weaken them.
type Settings struct {
	AutoLockMinutes       int  `json:"autoLockMinutes"` // 0 = never
	LockOnSuspend         bool `json:"lockOnSuspend"`   // Windows lock, sleep, user switch
	ClipboardClearSeconds int  `json:"clipboardClearSeconds"`
	HideCodes             bool `json:"hideCodes"`
	BlockScreenCapture    bool `json:"blockScreenCapture"`
}

// DefaultSettings returns the settings of a new vault.
func DefaultSettings() Settings {
	return Settings{
		AutoLockMinutes:       10,
		LockOnSuspend:         true,
		ClipboardClearSeconds: 30,
		BlockScreenCapture:    true,
	}
}

func (s *Settings) normalize() {
	s.AutoLockMinutes = min(max(s.AutoLockMinutes, 0), 24*60)
	s.ClipboardClearSeconds = min(max(s.ClipboardClearSeconds, 0), 600)
}

// Data is the decrypted vault content.
type Data struct {
	Entries      []Entry    `json:"entries"`
	Settings     Settings   `json:"settings"`
	LastBackupAt int64      `json:"lastBackupAt,omitempty"`
	Sync         *SyncState `json:"sync,omitempty"` // nil while sync is off
}

func (d *Data) clone() *Data {
	c := *d
	c.Entries = slices.Clone(d.Entries)
	for i := range c.Entries {
		c.Entries[i] = c.Entries[i].clone()
	}
	c.Sync = d.Sync.clone()
	return &c
}

func (e *Entry) clone() Entry {
	c := *e
	c.Secret = bytes.Clone(e.Secret)
	c.Tags = slices.Clone(e.Tags)
	c.Stamps = maps.Clone(e.Stamps)
	return c
}

func (d *Data) wipe() {
	for i := range d.Entries {
		wipe(d.Entries[i].Secret)
	}
	clear(d.Entries)
	d.Entries = nil
	if d.Sync != nil {
		wipe(d.Sync.Key)
		d.Sync = nil
	}
}

func (d *Data) find(id string) *Entry {
	for i := range d.Entries {
		if d.Entries[i].ID == id {
			return &d.Entries[i]
		}
	}
	return nil
}

// Details are the user-editable fields of an entry.
type Details struct {
	Issuer  string   `json:"issuer"`
	Account string   `json:"account"`
	Icon    string   `json:"icon"`
	Tags    []string `json:"tags"`
	Notes   string   `json:"notes"`
}

func (d *Details) clean() error {
	d.Issuer = strings.TrimSpace(d.Issuer)
	d.Account = strings.TrimSpace(d.Account)
	d.Icon = strings.TrimSpace(d.Icon)
	switch {
	case d.Issuer == "" && d.Account == "":
		return errors.New("give this account a name")
	case len(d.Issuer) > 256 || len(d.Account) > 256:
		return errors.New("that name is too long")
	case len(d.Icon) > maxIconLen:
		return errors.New("that icon is not valid")
	case len(d.Notes) > maxNotesLen:
		return errors.New("the notes are too long")
	}
	tags := make([]string, 0, len(d.Tags))
	for _, t := range d.Tags {
		t = strings.Join(strings.Fields(t), " ")
		if t == "" || slices.ContainsFunc(tags, func(o string) bool { return strings.EqualFold(o, t) }) {
			continue
		}
		if utf8.RuneCountInString(t) > maxTagLen {
			return errors.New("tags can be at most 40 characters")
		}
		tags = append(tags, t)
	}
	if len(tags) > maxTags {
		return errors.New("an account can have at most 20 tags")
	}
	d.Tags = tags
	return nil
}
