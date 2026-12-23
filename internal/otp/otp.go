// Package otp implements HOTP (RFC 4226) and TOTP (RFC 6238) along with the
// de-facto standard formats used to exchange OTP credentials.
package otp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"strings"
	"time"
)

// Type is the moving factor of a credential.
type Type string

const (
	TOTP Type = "totp"
	HOTP Type = "hotp"
)

// Algorithm is the HMAC hash function of a credential.
type Algorithm string

const (
	SHA1   Algorithm = "SHA1"
	SHA256 Algorithm = "SHA256"
	SHA512 Algorithm = "SHA512"
)

const (
	DefaultDigits = 6
	DefaultPeriod = 30

	minDigits, maxDigits = 6, 8
	maxPeriod            = 3600
	maxSecretLen         = 1024
	maxLabelLen          = 256
)

var (
	ErrSecretEmpty   = errors.New("the setup key is empty")
	ErrSecretInvalid = errors.New("the setup key can only contain letters A–Z and digits 2–7")
)

// Credential is everything needed to compute codes for one account.
type Credential struct {
	Type      Type
	Issuer    string
	Account   string
	Secret    []byte
	Algorithm Algorithm
	Digits    int
	Period    int    // seconds, TOTP only
	Counter   uint64 // HOTP only
}

// Validate reports whether the credential can produce codes.
func (c *Credential) Validate() error {
	switch {
	case c.Type != TOTP && c.Type != HOTP:
		return fmt.Errorf("unsupported code type %q", c.Type)
	case len(c.Secret) == 0:
		return ErrSecretEmpty
	case len(c.Secret) > maxSecretLen:
		return errors.New("the setup key is too long")
	case c.Algorithm != SHA1 && c.Algorithm != SHA256 && c.Algorithm != SHA512:
		return fmt.Errorf("unsupported algorithm %q", c.Algorithm)
	case c.Digits < minDigits || c.Digits > maxDigits:
		return fmt.Errorf("codes must have %d to %d digits", minDigits, maxDigits)
	case c.Type == TOTP && (c.Period < 1 || c.Period > maxPeriod):
		return fmt.Errorf("the refresh period must be between 1 and %d seconds", maxPeriod)
	case len(c.Issuer) > maxLabelLen || len(c.Account) > maxLabelLen:
		return errors.New("the service or account name is too long")
	}
	return nil
}

func (a Algorithm) hash() func() hash.Hash {
	switch a {
	case SHA256:
		return sha256.New
	case SHA512:
		return sha512.New
	default:
		return sha1.New
	}
}

// Generate computes the code for an explicit counter value (RFC 4226 §5.3).
func Generate(secret []byte, counter uint64, digits int, alg Algorithm) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(alg.hash(), secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, value%mod)
}

// CodeAt returns the code valid at time t. For HOTP the stored counter is used
// and t is ignored.
func (c *Credential) CodeAt(t time.Time) string {
	if c.Type == HOTP {
		return Generate(c.Secret, c.Counter, c.Digits, c.Algorithm)
	}
	return Generate(c.Secret, uint64(max(t.Unix(), 0))/uint64(c.Period), c.Digits, c.Algorithm)
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// DecodeSecret parses a base32 setup key the way people actually type them:
// any case, with optional spaces, dashes and padding.
func DecodeSecret(s string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == ' ' || r == '-' || r == '\t' || r == '\n' || r == '\r' || r == '\u00a0':
			return -1
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		}
		return r
	}, s)
	clean = strings.TrimRight(clean, "=")
	if clean == "" {
		return nil, ErrSecretEmpty
	}
	out, err := b32.DecodeString(clean)
	if err != nil {
		for _, r := range clean {
			if !(r >= 'A' && r <= 'Z' || r >= '2' && r <= '7') {
				return nil, ErrSecretInvalid
			}
		}
		return nil, errors.New("the setup key looks incomplete — check that you copied all of it")
	}
	if len(out) == 0 {
		return nil, errors.New("the setup key is too short")
	}
	return out, nil
}

// EncodeSecret renders a secret as unpadded base32.
func EncodeSecret(b []byte) string { return b32.EncodeToString(b) }
