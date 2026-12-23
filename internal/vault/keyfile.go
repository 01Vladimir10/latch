package vault

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
)

// Key file layout (integers little-endian):
//
//	 0  magic "LATCHKEY"            8
//	 8  version                     2
//	10  device                     16
//	26  Argon2 passes               4
//	30  Argon2 memory (KiB)         4
//	34  Argon2 threads              1
//	35  salt                 saltLen
//	    nonce                      24   AAD = everything before
//	    encrypted sync key         48
//
// A key file lets a new device in with a password instead of the recovery
// code. Every device may publish one for its own password. Unlike sync files,
// key files can be attacked by guessing, so they get the same expensive key
// derivation as the vault itself, and only strong passwords are allowed.
const (
	keyMagic   = "LATCHKEY"
	keyVersion = 1
	keySuffix  = ".latchkey"
	keyKDFAt   = 8 + 2 + 16
	keyHeader  = keyKDFAt + 4 + 4 + 1 + saltLen
	keyFileLen = keyHeader + nonceLen + keyLen + tagLen
)

// maxKeyKDF bounds what a file from the storage can make a phone do.
var maxKeyKDF = kdfParams{Time: 10, Memory: 512 * 1024, Threads: 16}

func keyFileName(key []byte, device string) string { return SyncFilePrefix(key) + device + keySuffix }

// IsKeyFile reports whether name has the form of a key file.
func IsKeyFile(name string) bool {
	prefix, device, ok := strings.Cut(name, "-")
	device, ok2 := strings.CutSuffix(device, keySuffix)
	return ok && ok2 && len(prefix) == 16 && entryID.MatchString(device)
}

func sealKey(key []byte, device, password string, p kdfParams) ([]byte, error) {
	id, err := hex.DecodeString(device)
	if err != nil || len(id) != 16 {
		return nil, errors.New("invalid device")
	}
	file := make([]byte, 0, keyFileLen)
	file = append(file, keyMagic...)
	file = binary.LittleEndian.AppendUint16(file, keyVersion)
	file = append(file, id...)
	file = binary.LittleEndian.AppendUint32(file, p.Time)
	file = binary.LittleEndian.AppendUint32(file, p.Memory)
	file = append(file, p.Threads)
	file = append(file, randomBytes(saltLen)...)
	kek := p.derive(password, file[keyHeader-saltLen:])
	defer wipe(kek)
	return append(file, encrypt(kek, bytes.Clone(file), key)...), nil
}

// OpenKeyFile returns the sync key from a key file.
func OpenKeyFile(name string, file []byte, password string) ([]byte, error) {
	if len(file) < keyKDFAt || string(file[:len(keyMagic)]) != keyMagic {
		return nil, ErrCorrupt
	}
	if binary.LittleEndian.Uint16(file[8:]) > keyVersion {
		return nil, ErrNewerVersion
	}
	if len(file) != keyFileLen || binary.LittleEndian.Uint16(file[8:]) != keyVersion {
		return nil, ErrCorrupt
	}
	p := kdfParams{
		Time:    binary.LittleEndian.Uint32(file[keyKDFAt:]),
		Memory:  binary.LittleEndian.Uint32(file[keyKDFAt+4:]),
		Threads: file[keyKDFAt+8],
	}
	if !p.ok() || p.Time > maxKeyKDF.Time || p.Memory > maxKeyKDF.Memory || p.Threads > maxKeyKDF.Threads {
		return nil, ErrCorrupt
	}
	if checkPasswordLen(password) != nil {
		return nil, ErrWrongPassword
	}
	kek := p.derive(password, file[keyHeader-saltLen:keyHeader])
	defer wipe(kek)
	key, err := decrypt(kek, file[:keyHeader:keyHeader], file[keyHeader:])
	if err != nil {
		return nil, ErrWrongPassword
	}
	if name != keyFileName(key, hex.EncodeToString(file[10:keyKDFAt])) {
		wipe(key)
		return nil, ErrCorrupt
	}
	return key, nil
}

// SetSyncPassword lets other devices join with password. The caller checks its
// strength.
func (v *Vault) SetSyncPassword(password string) error {
	if err := checkNewPassword(password); err != nil {
		return err
	}
	var key []byte
	var device string
	if err := v.Read(func(d *Data) {
		if d.Sync != nil {
			key, device = bytes.Clone(d.Sync.Key), d.Sync.Device
		}
	}); err != nil {
		return err
	}
	if key == nil {
		return ErrSyncOff
	}
	defer wipe(key)
	// Slow, so without holding up everything else.
	box, err := sealKey(key, device, password, v.syncKDF)
	if err != nil {
		return err
	}
	return v.update(func(d *Data) error {
		if d.Sync == nil || d.Sync.Device != device {
			return ErrSyncOff // turned off meanwhile
		}
		d.Sync.KeyBox = box
		return nil
	})
}

// KeyFile returns this device's key file; it is nil if no password was set.
func (v *Vault) KeyFile() (name string, file []byte, err error) {
	err = v.Read(func(d *Data) {
		if d.Sync != nil && d.Sync.KeyBox != nil {
			name, file = keyFileName(d.Sync.Key, d.Sync.Device), bytes.Clone(d.Sync.KeyBox)
		}
	})
	return name, file, err
}
