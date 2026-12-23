package otp

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
)

// Batch is the result of decoding one Google Authenticator export QR code.
// Large exports are split over several codes that share an ID.
type Batch struct {
	Credentials []*Credential
	Skipped     int // entries using algorithms we cannot compute (MD5) or malformed
	Index       int // zero-based
	Size        int
	ID          int32
}

var errMigration = errors.New("this Google Authenticator export is damaged or incomplete")

// IsMigrationURI reports whether raw is a Google Authenticator export link.
func IsMigrationURI(raw string) bool {
	return len(raw) >= 20 && strings.EqualFold(raw[:20], "otpauth-migration://")
}

// ParseMigrationURI decodes "otpauth-migration://offline?data=…", the format
// produced by Google Authenticator's "Transfer accounts" feature.
func ParseMigrationURI(raw string) (*Batch, error) {
	raw = strings.TrimSpace(raw)
	if !IsMigrationURI(raw) {
		return nil, ErrNotOTP
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errMigration
	}
	// Unescaped "+" characters come back from Query() as spaces.
	data := strings.ReplaceAll(u.Query().Get("data"), " ", "+")
	data = strings.TrimRight(data, "=")
	data = strings.NewReplacer("-", "+", "_", "/").Replace(data)
	msg, err := base64.RawStdEncoding.DecodeString(data)
	if err != nil || len(msg) == 0 {
		return nil, errMigration
	}
	return parseMigrationPayload(msg)
}

func parseMigrationPayload(msg []byte) (*Batch, error) {
	b := &Batch{Size: 1}
	err := eachField(msg, func(num int, varint uint64, data []byte) error {
		switch {
		case num == 1 && data != nil:
			c, err := parseMigrationEntry(data)
			if err != nil {
				return err
			}
			if c == nil || c.Validate() != nil {
				b.Skipped++
			} else {
				b.Credentials = append(b.Credentials, c)
			}
		case num == 3 && data == nil:
			b.Size = int(int32(varint))
		case num == 4 && data == nil:
			b.Index = int(int32(varint))
		case num == 5 && data == nil:
			b.ID = int32(varint)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if b.Size < 1 {
		b.Size = 1
	}
	if b.Size > 1000 || b.Index < 0 || b.Index >= b.Size {
		return nil, errMigration
	}
	if len(b.Credentials) == 0 && b.Skipped == 0 {
		return nil, errMigration
	}
	return b, nil
}

// parseMigrationEntry returns nil without an error for unsupported entries.
func parseMigrationEntry(msg []byte) (*Credential, error) {
	c := &Credential{Type: TOTP, Algorithm: SHA1, Digits: DefaultDigits, Period: DefaultPeriod}
	unsupported := false
	var name string
	err := eachField(msg, func(num int, varint uint64, data []byte) error {
		switch {
		case num == 1 && data != nil:
			c.Secret = append([]byte(nil), data...)
		case num == 2 && data != nil:
			name = strings.ToValidUTF8(string(data), "")
		case num == 3 && data != nil:
			c.Issuer = strings.TrimSpace(strings.ToValidUTF8(string(data), ""))
		case num == 4 && data == nil:
			switch varint {
			case 0, 1:
			case 2:
				c.Algorithm = SHA256
			case 3:
				c.Algorithm = SHA512
			default:
				unsupported = true
			}
		case num == 5 && data == nil:
			switch varint {
			case 0, 1:
			case 2:
				c.Digits = 8
			default:
				unsupported = true
			}
		case num == 6 && data == nil:
			switch varint {
			case 0, 2:
			case 1:
				c.Type, c.Period = HOTP, 0
			default:
				unsupported = true
			}
		case num == 7 && data == nil:
			c.Counter = varint
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if unsupported {
		return nil, nil
	}
	if c.Type == TOTP {
		c.Counter = 0
	}
	c.Issuer, c.Account = splitLabel(strings.TrimSpace(name), c.Issuer)
	return c, nil
}

// eachField walks the top-level fields of a protobuf message. data is non-nil
// only for length-delimited fields; fixed-width fields are skipped.
func eachField(msg []byte, fn func(num int, varint uint64, data []byte) error) error {
	for len(msg) > 0 {
		tag, n := uvarint(msg)
		if n == 0 || tag>>3 == 0 || tag>>3 > 1<<29 {
			return errMigration
		}
		msg = msg[n:]
		num := int(tag >> 3)
		switch tag & 7 {
		case 0:
			v, n := uvarint(msg)
			if n == 0 {
				return errMigration
			}
			msg = msg[n:]
			if err := fn(num, v, nil); err != nil {
				return err
			}
		case 1:
			if len(msg) < 8 {
				return errMigration
			}
			msg = msg[8:]
		case 2:
			l, n := uvarint(msg)
			if n == 0 || l > uint64(len(msg)-n) {
				return errMigration
			}
			data := msg[n : n+int(l) : n+int(l)]
			msg = msg[n+int(l):]
			if err := fn(num, 0, data); err != nil {
				return err
			}
		case 5:
			if len(msg) < 4 {
				return errMigration
			}
			msg = msg[4:]
		default:
			return errMigration
		}
	}
	return nil
}

func uvarint(b []byte) (v uint64, n int) {
	for i := 0; i < len(b) && i < 10; i++ {
		if i == 9 && b[i] > 1 {
			return 0, 0
		}
		v |= uint64(b[i]&0x7f) << (7 * i)
		if b[i] < 0x80 {
			return v, i + 1
		}
	}
	return 0, 0
}
