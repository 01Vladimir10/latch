package vault

import (
	"bytes"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"latch/internal/otp"
)

var (
	ErrLocked   = errors.New("the vault is locked")
	ErrExists   = errors.New("a vault already exists")
	ErrNoVault  = errors.New("no vault has been created yet")
	ErrNotFound = errors.New("that account no longer exists")
)

// MinPasswordLen is the minimum master password length in characters.
const MinPasswordLen = 12

const maxPasswordLen = 1024 // bytes

// Vault is a password-protected store. It is safe for concurrent use.
type Vault struct {
	path    string
	kdf     kdfParams
	syncKDF kdfParams // for key files, which leave this device
	now     func() time.Time

	// OnChange, if set before first use, is called after every saved change
	// except those that arrived by sync. It must not block or use the vault.
	OnChange func()

	mu     sync.Mutex
	header []byte // salt, KDF parameters and wrapped key
	key    []byte // vault key; nil while locked
	data   *Data  // nil while locked
}

// New returns a locked vault backed by the file at path.
func New(path string) *Vault {
	return &Vault{path: path, kdf: defaultKDF, syncKDF: defaultKDF, now: time.Now}
}

func (v *Vault) previousPath() string { return v.path + ".previous" }

// Exists reports whether a vault file (or its previous version) is present.
func (v *Vault) Exists() (bool, error) {
	for _, p := range []string{v.path, v.previousPath()} {
		if _, err := os.Stat(p); err == nil {
			return true, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("can't access the vault: %w", err)
		}
	}
	return false, nil
}

// HasPrevious reports whether an intact previous version can be restored.
func (v *Vault) HasPrevious() bool {
	b, err := readVaultFile(v.previousPath())
	return err == nil && checkFile(b) == nil
}

// Unlocked reports whether the vault is open.
func (v *Vault) Unlocked() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.key != nil
}

func checkNewPassword(pw string) error {
	if len([]rune(pw)) < MinPasswordLen {
		return fmt.Errorf("use at least %d characters", MinPasswordLen)
	}
	return checkPasswordLen(pw)
}

func checkPasswordLen(pw string) error {
	if len(pw) > maxPasswordLen {
		return errors.New("that password is too long")
	}
	return nil
}

// SecretLen is the length of the secret that NewSecured expects.
const SecretLen = 32

// NewSecured is for devices with secure key storage: instead of a password the
// vault takes a random secret, as text from SecretPassword.
func NewSecured(path string) *Vault {
	v := New(path)
	v.kdf = secretKDF
	return v
}

// SecretPassword turns a random secret into what Create and Unlock accept.
func SecretPassword(secret []byte) (string, error) {
	if len(secret) != SecretLen {
		return "", errors.New("the vault secret has the wrong length")
	}
	return hex.EncodeToString(secret), nil
}

// Erase locks the vault and deletes it from this device.
func (v *Vault) Erase() error {
	v.Lock()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.removeStaleTemp()
	for _, p := range []string{v.path, v.previousPath()} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Create makes a new, empty, unlocked vault. It never overwrites one.
func (v *Vault) Create(password string) error {
	if err := checkNewPassword(password); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if exists, err := v.Exists(); err != nil {
		return err
	} else if exists {
		return ErrExists
	}
	if err := os.MkdirAll(filepath.Dir(v.path), 0o700); err != nil {
		return fmt.Errorf("can't create the vault folder: %w", err)
	}
	header, key := newHeader(password, v.kdf)
	data := &Data{Settings: DefaultSettings()}
	if err := v.write(header, key, data); err != nil {
		wipe(key)
		return err
	}
	v.header, v.key, v.data = header, key, data
	return nil
}

// Unlock opens the vault with the master password.
func (v *Vault) Unlock(password string) error {
	if err := checkPasswordLen(password); err != nil {
		return ErrWrongPassword
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key != nil {
		return nil
	}
	file, err := readVaultFile(v.path)
	if errors.Is(err, fs.ErrNotExist) {
		if v.HasPrevious() {
			return ErrCorrupt // the UI offers to restore the previous version
		}
		return ErrNoVault
	} else if err != nil {
		return err
	}
	header, key, data, err := open(file, password)
	if errors.Is(err, ErrNotVault) {
		return ErrCorrupt
	} else if err != nil {
		return err
	}
	v.header, v.key, v.data = header, key, data
	v.purgeTrash()
	v.removeStaleTemp()
	return nil
}

// removeStaleTemp deletes (encrypted) temporary files left by a crash.
func (v *Vault) removeStaleTemp() {
	entries, err := os.ReadDir(filepath.Dir(v.path))
	if err != nil {
		return
	}
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, filepath.Base(v.path)+".") && strings.HasSuffix(name, ".tmp") {
			os.Remove(filepath.Join(filepath.Dir(v.path), name))
		}
	}
}

// Lock wipes the key and all secrets from memory.
func (v *Vault) Lock() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.data != nil {
		v.data.wipe()
	}
	wipe(v.key)
	v.header, v.key, v.data = nil, nil, nil
}

// RestorePrevious replaces a damaged vault file with the version that existed
// before the last save. The damaged file is kept next to it.
func (v *Vault) RestorePrevious() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.key != nil {
		return errors.New("lock the vault first")
	}
	prev, err := readVaultFile(v.previousPath())
	if err != nil {
		return errors.New("there is no previous version to restore")
	}
	if err := checkFile(prev); err != nil {
		return err
	}
	if cur, err := readVaultFile(v.path); err == nil {
		if checkFile(cur) == nil {
			return errors.New("the vault file is not damaged")
		}
		if err := writeFile(v.path+".damaged", cur); err != nil {
			return err
		}
	}
	return writeFile(v.path, prev)
}

// verify checks password against the open vault. Callers hold v.mu.
func (v *Vault) verify(password string) error {
	if v.key == nil {
		return ErrLocked
	}
	if checkPasswordLen(password) != nil {
		return ErrWrongPassword
	}
	key, err := unwrapKey(v.header, password)
	if err != nil {
		return err
	}
	defer wipe(key)
	if subtle.ConstantTimeCompare(key, v.key) != 1 {
		return ErrWrongPassword
	}
	return nil
}

// VerifyPassword re-authenticates the user while the vault is open.
func (v *Vault) VerifyPassword(password string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.verify(password)
}

// ChangePassword re-encrypts the vault under a new password and a new random
// vault key, and replaces the previous version so the old password can no
// longer open any file the app manages.
func (v *Vault) ChangePassword(current, next string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.verify(current); err != nil {
		return err
	}
	if err := checkNewPassword(next); err != nil {
		return err
	}
	data := v.data.clone()
	defer func() { data.wipe() }() // whichever copy is no longer used
	if s := data.Sync; s != nil && s.KeyBox != nil {
		box, err := sealKey(s.Key, s.Device, next, v.syncKDF)
		if err != nil {
			return err
		}
		s.KeyBox = box
	}
	header, key := newHeader(next, v.kdf)
	file, err := seal(header, key, data)
	if err != nil {
		wipe(key)
		return err
	}
	if err := writeFile(v.path, file); err != nil {
		wipe(key)
		return err
	}
	wipe(v.key)
	v.header, v.key = header, key
	v.data, data = data, v.data
	if v.OnChange != nil {
		v.OnChange()
	}
	if err := writeFile(v.previousPath(), file); err != nil {
		if rmErr := os.Remove(v.previousPath()); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return fmt.Errorf("your password was changed, but an older copy at %s could not be removed: %w", v.previousPath(), rmErr)
		}
	}
	return nil
}

// Read calls fn with the decrypted data. fn must not retain references.
func (v *Vault) Read(fn func(*Data)) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.data == nil {
		return ErrLocked
	}
	fn(v.data)
	return nil
}

// update applies fn to a copy of the data and only commits it once it is
// safely on disk, so memory and disk can never disagree.
func (v *Vault) update(fn func(*Data) error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.data == nil {
		return ErrLocked
	}
	next := v.data.clone()
	if err := fn(next); err != nil {
		next.wipe()
		return err
	}
	stampChanges(v.data, next, v.now())
	if err := v.commit(next); err != nil {
		return err
	}
	if v.OnChange != nil {
		v.OnChange()
	}
	return nil
}

// commit saves next and makes it current. Callers hold v.mu.
func (v *Vault) commit(next *Data) error {
	if err := v.write(v.header, v.key, next); err != nil {
		next.wipe()
		return err
	}
	v.data.wipe()
	v.data = next
	return nil
}

func (v *Vault) write(header, key []byte, data *Data) error {
	file, err := seal(header, key, data)
	if err != nil {
		return err
	}
	// Keep the last good version. Never let a damaged file replace it.
	if cur, err := readVaultFile(v.path); err == nil && checkFile(cur) == nil {
		if err := writeFile(v.previousPath(), cur); err != nil {
			return err
		}
	}
	return writeFile(v.path, file)
}

func (v *Vault) purgeTrash() {
	cutoff := v.now().Add(-TrashRetention).Unix()
	expired := func(e Entry) bool { return e.DeletedAt != 0 && e.DeletedAt < cutoff }
	if !slices.ContainsFunc(v.data.Entries, expired) {
		return
	}
	next := v.data.clone()
	next.Entries = slices.DeleteFunc(next.Entries, expired)
	stampChanges(v.data, next, v.now())
	_ = v.commit(next) // best effort; retried next unlock
}

// NewEntry is a credential to be added together with its display details.
type NewEntry struct {
	Credential *otp.Credential
	Details    Details
}

// Add stores new accounts in a single write and returns their IDs. Secrets
// are copied.
func (v *Vault) Add(items ...NewEntry) ([]string, error) {
	ids := make([]string, 0, len(items))
	err := v.update(func(d *Data) error {
		if len(d.Entries)+len(items) > maxEntries {
			return errors.New("the vault is full")
		}
		for _, it := range items {
			c, det := it.Credential, it.Details
			if err := c.Validate(); err != nil {
				return err
			}
			if err := det.clean(); err != nil {
				return err
			}
			id := newID()
			d.Entries = append(d.Entries, Entry{
				ID: id, Type: c.Type, Issuer: det.Issuer, Account: det.Account,
				Secret: bytes.Clone(c.Secret), Algorithm: c.Algorithm, Digits: c.Digits,
				Period: c.Period, Counter: c.Counter, Icon: det.Icon, Tags: det.Tags,
				Notes: det.Notes, CreatedAt: v.now().Unix(),
			})
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// HasCredential reports whether an active account already uses c.
func (v *Vault) HasCredential(c *otp.Credential) bool {
	found := false
	_ = v.Read(func(d *Data) {
		found = slices.ContainsFunc(d.Entries, func(e Entry) bool { return e.DeletedAt == 0 && e.sameCredential(c) })
	})
	return found
}

func (v *Vault) updateEntry(id string, fn func(*Entry) error) error {
	return v.update(func(d *Data) error {
		e := d.find(id)
		if e == nil {
			return ErrNotFound
		}
		return fn(e)
	})
}

// SetDetails replaces the editable fields of an account.
func (v *Vault) SetDetails(id string, det Details) error {
	if err := det.clean(); err != nil {
		return err
	}
	return v.updateEntry(id, func(e *Entry) error {
		e.Issuer, e.Account, e.Icon, e.Tags, e.Notes = det.Issuer, det.Account, det.Icon, det.Tags, det.Notes
		return nil
	})
}

// EditDetails changes only the fields that differ between base, which is what
// the editor started from, and next. Changes that arrived from another device
// in the meantime are kept.
func (v *Vault) EditDetails(id string, base, next Details) error {
	return v.updateEntry(id, func(e *Entry) error {
		if next.Issuer == base.Issuer {
			next.Issuer = e.Issuer
		}
		if next.Account == base.Account {
			next.Account = e.Account
		}
		if next.Icon == base.Icon {
			next.Icon = e.Icon
		}
		if slices.Equal(next.Tags, base.Tags) {
			next.Tags = slices.Clone(e.Tags)
		}
		if next.Notes == base.Notes {
			next.Notes = e.Notes
		}
		if err := next.clean(); err != nil {
			return err
		}
		e.Issuer, e.Account, e.Icon, e.Tags, e.Notes = next.Issuer, next.Account, next.Icon, next.Tags, next.Notes
		return nil
	})
}

// SetFavorite pins or unpins an account.
func (v *Vault) SetFavorite(id string, fav bool) error {
	return v.updateEntry(id, func(e *Entry) error { e.Favorite = fav; return nil })
}

// Trash moves an account to the trash.
func (v *Vault) Trash(id string) error {
	return v.updateEntry(id, func(e *Entry) error { e.DeletedAt = v.now().Unix(); return nil })
}

// Restore takes an account out of the trash.
func (v *Vault) Restore(id string) error {
	return v.updateEntry(id, func(e *Entry) error { e.DeletedAt = 0; return nil })
}

// Delete permanently removes an account that is already in the trash.
func (v *Vault) Delete(id string) error {
	return v.update(func(d *Data) error {
		e := d.find(id)
		if e == nil {
			return ErrNotFound
		}
		if e.DeletedAt == 0 {
			return errors.New("move the account to the trash first")
		}
		wipe(e.Secret)
		d.Entries = slices.DeleteFunc(d.Entries, func(o Entry) bool { return o.ID == id })
		return nil
	})
}

// AdvanceCounter moves an HOTP account to its next code. The new counter is
// on disk before this returns, so a code can never be shown twice.
func (v *Vault) AdvanceCounter(id string) error {
	return v.updateEntry(id, func(e *Entry) error {
		if e.Type != otp.HOTP {
			return errors.New("this account does not use a counter")
		}
		e.Counter++
		return nil
	})
}

// SetSettings stores new settings.
func (v *Vault) SetSettings(s Settings) error {
	s.normalize()
	return v.update(func(d *Data) error { d.Settings = s; return nil })
}

// Export returns an encrypted backup protected by the master password, which
// the caller must supply again. It has its own salt and key.
func (v *Vault) Export(password string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.verify(password); err != nil {
		return nil, err
	}
	header, key := newHeader(password, v.kdf)
	defer wipe(key)
	// A backup holds accounts, not access to sync: old backups tend to linger.
	data := v.data.clone()
	defer data.wipe()
	data.forgetSync()
	return seal(header, key, data)
}

// WriteBackup exports the vault to path and records when that happened.
func (v *Vault) WriteBackup(path, password string) error {
	if same, err := v.isOwnFile(path); err != nil {
		return err
	} else if same {
		return errors.New("choose a different place — that is the vault itself")
	}
	file, err := v.Export(password)
	if err != nil {
		return err
	}
	if err := writeFile(path, file); err != nil {
		return err
	}
	return v.update(func(d *Data) error { d.LastBackupAt = v.now().Unix(); return nil })
}

func (v *Vault) isOwnFile(path string) (bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	for _, own := range []string{v.path, v.previousPath()} {
		ownAbs, err := filepath.Abs(own)
		if err != nil {
			return false, err
		}
		if strings.EqualFold(abs, ownAbs) {
			return true, nil
		}
		a, errA := os.Stat(abs)
		b, errB := os.Stat(ownAbs)
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return true, nil
		}
	}
	return false, nil
}

// ImportResult summarises a restored backup.
type ImportResult struct {
	Added    int `json:"added"`
	Existing int `json:"existing"`
}

// ImportBackup merges the accounts of a backup file into the open vault.
// Accounts that already exist are left alone, apart from being taken out of
// the trash and having HOTP counters moved forward.
func (v *Vault) ImportBackup(path, password string) (ImportResult, error) {
	var res ImportResult
	if !v.Unlocked() {
		return res, ErrLocked
	}
	if checkPasswordLen(password) != nil {
		return res, ErrWrongPassword
	}
	file, err := readVaultFile(path)
	if err != nil {
		return res, err
	}
	_, key, backup, err := open(file, password)
	if err != nil {
		return res, err
	}
	wipe(key)
	defer backup.wipe()

	err = v.update(func(d *Data) error {
		res = ImportResult{}
		for _, in := range backup.Entries {
			if in.DeletedAt != 0 || in.Credential().Validate() != nil {
				continue
			}
			i := slices.IndexFunc(d.Entries, func(e Entry) bool { return e.sameCredential(in.Credential()) })
			if i >= 0 {
				d.Entries[i].DeletedAt = 0
				d.Entries[i].Counter = max(d.Entries[i].Counter, in.Counter)
				res.Existing++
				continue
			}
			if len(d.Entries) >= maxEntries {
				return errors.New("the vault is full")
			}
			in.Secret = bytes.Clone(in.Secret)
			in.Tags = slices.Clone(in.Tags)
			// While synced, the old ID may have been deleted for good.
			if in.ID == "" || d.Sync != nil || d.find(in.ID) != nil {
				in.ID = newID()
			}
			in.Stamps = nil
			d.Entries = append(d.Entries, in)
			res.Added++
		}
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return res, nil
}

// readVaultFile reads a file with a size limit.
func readVaultFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFileLen+1))
	if err != nil {
		return nil, err
	}
	return b, nil
}

// writeFile durably and atomically replaces path: the content is written to a
// temporary file, flushed, read back and compared before the swap.
func writeFile(path string, content []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("can't save: %w", err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
			err = fmt.Errorf("can't save: %w", err)
		}
	}()
	if _, err = f.Write(content); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	check, err := os.ReadFile(tmp)
	if err != nil {
		return err
	}
	if !bytes.Equal(check, content) {
		return errors.New("the data written to disk does not match")
	}
	return replaceFile(tmp, path)
}
