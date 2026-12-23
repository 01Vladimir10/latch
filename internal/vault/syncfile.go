package vault

import (
	"bytes"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// Sync file layout (integers little-endian):
//
//	 0  magic "LATCHSYN"            8
//	 8  version                     2
//	10  device                     16
//	26  nonce                      24   AAD = bytes [0, 26)
//	50  encrypted, padded JSON      n
//
// The key comes from the random sync key, not from a password, so the files
// cannot be opened by guessing. The device is authenticated and must match the
// file name: whoever stores the files cannot pass one device's off as another's.
const (
	syncMagic   = "LATCHSYN"
	syncVersion = 1
	syncHeader  = 8 + 2 + 16
	syncSuffix  = ".latchsync"
)

func deriveSync(key []byte, purpose string, n int) []byte {
	b, err := hkdf.Key(sha256.New, key, nil, "latch sync v1 "+purpose, n)
	if err != nil {
		panic(err) // only possible with an absurd length
	}
	return b
}

// SyncFilePrefix starts the names of all files that belong to a sync key. It
// reveals nothing about the key.
func SyncFilePrefix(key []byte) string { return hex.EncodeToString(deriveSync(key, "group", 8)) + "-" }

// SyncFilePrefix is the prefix for the open vault.
func (v *Vault) SyncFilePrefix() (prefix string, err error) {
	err = ErrSyncOff
	if e := v.Read(func(d *Data) {
		if d.Sync != nil {
			prefix, err = SyncFilePrefix(d.Sync.Key), nil
		}
	}); e != nil {
		return "", e
	}
	return prefix, err
}

func syncFileName(key []byte, device string) string { return SyncFilePrefix(key) + device + syncSuffix }

// IsSyncFile reports whether name has the form of a sync file with prefix.
func IsSyncFile(name, prefix string) bool {
	device, ok := strings.CutPrefix(name, prefix)
	device, ok2 := strings.CutSuffix(device, syncSuffix)
	return ok && ok2 && entryID.MatchString(device)
}

// IsAnySyncFile reports whether name has the form of a sync file of any key.
func IsAnySyncFile(name string) bool {
	prefix, _, ok := strings.Cut(name, "-")
	return ok && len(prefix) == 16 && IsSyncFile(name, prefix+"-")
}

func sealSnapshot(key []byte, device string, s *snapshot) ([]byte, error) {
	id, err := hex.DecodeString(device)
	if err != nil || len(id) != 16 {
		return nil, errors.New("invalid device")
	}
	plain, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	padded := pad(plain)
	defer wipe(padded)
	header := binary.LittleEndian.AppendUint16([]byte(syncMagic), syncVersion)
	header = append(header, id...)
	k := deriveSync(key, "file", keyLen)
	defer wipe(k)
	out := append(bytes.Clone(header), encrypt(k, header, padded)...)
	if len(out) > maxFileLen {
		return nil, errors.New("there is too much to sync")
	}
	return out, nil
}

func openSnapshot(key []byte, name string, file []byte) (device string, s *snapshot, err error) {
	if len(file) < syncHeader || len(file) > maxFileLen || string(file[:len(syncMagic)]) != syncMagic {
		return "", nil, ErrCorrupt
	}
	if v := binary.LittleEndian.Uint16(file[8:]); v > syncVersion {
		return "", nil, ErrNewerVersion
	} else if v != syncVersion {
		return "", nil, ErrCorrupt
	}
	device = hex.EncodeToString(file[10:syncHeader])
	if name != syncFileName(key, device) {
		return "", nil, ErrCorrupt
	}
	k := deriveSync(key, "file", keyLen)
	defer wipe(k)
	plain, err := decrypt(k, file[:syncHeader:syncHeader], file[syncHeader:])
	if err != nil {
		return "", nil, ErrCorrupt
	}
	defer wipe(plain)
	s = &snapshot{}
	if json.Unmarshal(plain, s) != nil {
		return "", nil, ErrCorrupt
	}
	return device, s, nil
}
