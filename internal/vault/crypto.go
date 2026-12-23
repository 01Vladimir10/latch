// Package vault stores OTP credentials in a single authenticated, encrypted
// file. See docs/SECURITY.md for the format and threat model.
package vault

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"runtime/debug"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/text/unicode/norm"
)

var (
	ErrWrongPassword = errors.New("incorrect password")
	ErrCorrupt       = errors.New("the vault file is damaged")
	ErrNotVault      = errors.New("this file is not a Latch vault or backup")
	ErrNewerVersion  = errors.New("this vault was created by a newer version of Latch")
)

// File layout (integers little-endian):
//
//	 0  magic "LATCHVLT"            8
//	 8  version                     2
//	10  kdf id (1 = Argon2id)       1
//	11  Argon2 time                 4
//	15  Argon2 memory (KiB)         4
//	19  Argon2 parallelism          1
//	20  salt                       32
//	52  key-wrap nonce             24   AAD = bytes [0, 52)
//	76  wrapped vault key          48
//	124 payload nonce              24   AAD = bytes [0, 124)
//	148 encrypted payload           n
//	end SHA-256 of everything above 32
//
// The trailing checksum is not a security feature (Poly1305 is). It only lets
// us tell "damaged file" apart from "wrong password".
const (
	magic         = "LATCHVLT"
	formatVersion = 1
	kdfArgon2id   = 1

	saltLen     = 32
	keyLen      = chacha20poly1305.KeySize
	nonceLen    = chacha20poly1305.NonceSizeX
	tagLen      = chacha20poly1305.Overhead
	wrapAADLen  = 8 + 2 + 1 + 4 + 4 + 1 + saltLen
	headerLen   = wrapAADLen + nonceLen + keyLen + tagLen
	checksumLen = sha256.Size
	minFileLen  = headerLen + nonceLen + tagLen + checksumLen
	maxFileLen  = 64 << 20

	// Payloads are padded to this size so the file length does not reveal
	// how many accounts are stored.
	padBlock = 4096
)

type kdfParams struct {
	Time    uint32
	Memory  uint32 // KiB
	Threads uint8
}

// Well above both the OWASP minimum (19 MiB, t=2) and RFC 9106's second
// recommended profile (64 MiB, t=3, p=4).
var defaultKDF = kdfParams{Time: 3, Memory: 256 * 1024, Threads: 4}

// secretKDF is for vaults locked with a random 256-bit secret instead of a
// password. Guessing that is hopeless however fast each attempt is.
var secretKDF = kdfParams{Time: 1, Memory: 64, Threads: 1}

// ok bounds parameters read from disk so that a malicious file cannot make us
// allocate unbounded memory or spin forever.
func (p kdfParams) ok() bool {
	return p.Time >= 1 && p.Time <= 64 && p.Threads >= 1 && p.Threads <= 64 &&
		p.Memory >= 8*uint32(p.Threads) && p.Memory <= 2*1024*1024
}

func (p kdfParams) derive(password string, salt []byte) []byte {
	// Normalise so that the same password typed through different keyboard
	// layouts or input methods yields the same bytes.
	pw := norm.NFKC.Bytes([]byte(password))
	defer wipe(pw)
	key := argon2.IDKey(pw, salt, p.Time, p.Memory, p.Threads, keyLen)
	debug.FreeOSMemory() // hand the Argon2 working memory back right away
	return key
}

// wipe zeroes b. Go's garbage collector may have copied data elsewhere, so
// this narrows the exposure window rather than guaranteeing erasure.
func wipe(b []byte) {
	clear(b)
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // never returns an error; aborts the process on failure
	return b
}

func encrypt(key, aad, plaintext []byte) []byte {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		panic(err) // only possible with a wrong key length
	}
	nonce := randomBytes(nonceLen)
	return aead.Seal(nonce, nonce, plaintext, aad)
}

func decrypt(key, aad, box []byte) ([]byte, error) {
	if len(box) < nonceLen+tagLen {
		return nil, ErrCorrupt
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, box[:nonceLen], box[nonceLen:], aad)
}

// newHeader creates a fresh random vault key and wraps it with password.
func newHeader(password string, p kdfParams) (header, key []byte) {
	header = make([]byte, 0, headerLen)
	header = append(header, magic...)
	header = binary.LittleEndian.AppendUint16(header, formatVersion)
	header = append(header, kdfArgon2id)
	header = binary.LittleEndian.AppendUint32(header, p.Time)
	header = binary.LittleEndian.AppendUint32(header, p.Memory)
	header = append(header, p.Threads)
	header = append(header, randomBytes(saltLen)...)

	kek := p.derive(password, header[wrapAADLen-saltLen:wrapAADLen])
	defer wipe(kek)
	key = randomBytes(keyLen)
	header = append(header, encrypt(kek, header[:wrapAADLen:wrapAADLen], key)...)
	return header, key
}

// unwrapKey recovers the vault key from a header using password.
func unwrapKey(header []byte, password string) ([]byte, error) {
	p := kdfParams{
		Time:    binary.LittleEndian.Uint32(header[11:]),
		Memory:  binary.LittleEndian.Uint32(header[15:]),
		Threads: header[19],
	}
	if header[10] != kdfArgon2id || !p.ok() {
		return nil, ErrCorrupt
	}
	kek := p.derive(password, header[wrapAADLen-saltLen:wrapAADLen])
	defer wipe(kek)
	key, err := decrypt(kek, header[:wrapAADLen], header[wrapAADLen:headerLen])
	if err != nil {
		return nil, ErrWrongPassword
	}
	return key, nil
}

// pad extends JSON to a multiple of padBlock and wipes the original. JSON
// permits trailing whitespace, which makes it free padding.
func pad(plain []byte) []byte {
	padded := make([]byte, (len(plain)/padBlock+1)*padBlock)
	n := copy(padded, plain)
	copy(padded[n:], bytes.Repeat([]byte{' '}, len(padded)-n))
	wipe(plain)
	return padded
}

// seal encrypts data under an existing header and key.
func seal(header, key []byte, data *Data) ([]byte, error) {
	plain, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	padded := pad(plain)
	defer wipe(padded)

	out := bytes.Clone(header)
	out = append(out, encrypt(key, header, padded)...)
	sum := sha256.Sum256(out)
	out = append(out, sum[:]...)
	if len(out) > maxFileLen {
		return nil, errors.New("the vault is too large")
	}
	return out, nil
}

// checkFile validates everything that can be checked without a password.
func checkFile(file []byte) error {
	if len(file) < len(magic) || string(file[:len(magic)]) != magic {
		return ErrNotVault
	}
	if len(file) < minFileLen || len(file) > maxFileLen {
		return ErrCorrupt
	}
	body := file[:len(file)-checksumLen]
	sum := sha256.Sum256(body)
	if subtle.ConstantTimeCompare(sum[:], file[len(body):]) != 1 {
		return ErrCorrupt
	}
	if binary.LittleEndian.Uint16(file[8:]) != formatVersion {
		return ErrNewerVersion
	}
	return nil
}

// open decrypts a vault file.
func open(file []byte, password string) (header, key []byte, data *Data, err error) {
	if err := checkFile(file); err != nil {
		return nil, nil, nil, err
	}
	header = bytes.Clone(file[:headerLen])
	if key, err = unwrapKey(header, password); err != nil {
		return nil, nil, nil, err
	}
	plain, err := decrypt(key, header, file[headerLen:len(file)-checksumLen])
	if err != nil {
		wipe(key)
		return nil, nil, nil, ErrCorrupt
	}
	defer wipe(plain)
	data = &Data{Settings: DefaultSettings()}
	if err := json.Unmarshal(plain, data); err != nil {
		wipe(key)
		return nil, nil, nil, ErrCorrupt
	}
	data.Settings.normalize()
	return header, key, data, nil
}
