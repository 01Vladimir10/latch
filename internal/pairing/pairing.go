// Package pairing is the QR code that adds a phone to synced devices. It holds
// the sync key, so it is as sensitive as the 24-word recovery code.
package pairing

import (
	"encoding/base64"
	"errors"
	"strings"

	"latch/internal/words"
)

// Not a link on purpose: a camera app must have nothing to open.
const prefix = "LATCH-PAIR:1:"

var (
	ErrNotPairing = errors.New("that is not a Latch pairing code. On your PC, open Settings → Sync → Add a phone")
	ErrNewer      = errors.New("that pairing code comes from a newer version of Latch. Update this app first")
)

// Encode returns the text of the QR code. The address only helps to choose the
// right Google account.
func Encode(key []byte, email string) (string, error) {
	if len(key) != words.KeyLen {
		return "", errors.New("the sync key has the wrong length")
	}
	enc := base64.RawURLEncoding
	return prefix + enc.EncodeToString(key) + ":" + enc.EncodeToString([]byte(email)), nil
}

// Decode reads the text of a QR code.
func Decode(text string) (key []byte, email string, err error) {
	rest, ok := strings.CutPrefix(text, prefix)
	if !ok {
		if strings.HasPrefix(text, "LATCH-PAIR:") {
			return nil, "", ErrNewer
		}
		return nil, "", ErrNotPairing
	}
	k, e, ok := strings.Cut(rest, ":")
	enc := base64.RawURLEncoding.Strict()
	key, err = enc.DecodeString(k)
	mail, mailErr := enc.DecodeString(e)
	if !ok || err != nil || mailErr != nil || len(key) != words.KeyLen || len(mail) > 320 {
		return nil, "", ErrNotPairing
	}
	return key, string(mail), nil
}
