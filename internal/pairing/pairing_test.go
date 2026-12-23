package pairing

import (
	"bytes"
	"errors"
	"testing"

	"latch/internal/qr"
)

func TestRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{0xfb, 7}, 16)
	text, err := Encode(key, "someone@example.com")
	if err != nil {
		t.Fatal(err)
	}
	png, err := qr.Encode(text, 6)
	if err != nil {
		t.Fatal(err)
	}
	found, err := qr.DecodeImage(png)
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	got, email, err := Decode(found[0])
	if err != nil || !bytes.Equal(got, key) || email != "someone@example.com" {
		t.Fatal(got, email, err)
	}
	if _, _, err := Decode(text[:len(text)-1] + "="); !errors.Is(err, ErrNotPairing) {
		t.Error(err)
	}
}

func TestRefusals(t *testing.T) {
	if _, err := Encode(make([]byte, 31), ""); err == nil {
		t.Error("a short key was accepted")
	}
	for text, want := range map[string]error{
		"":                       ErrNotPairing,
		"otpauth://totp/x":       ErrNotPairing,
		"LATCH-PAIR:2:whatever":  ErrNewer,
		"LATCH-PAIR:1:":          ErrNotPairing,
		"LATCH-PAIR:1:AAAA:AAAA": ErrNotPairing,
		"LATCH-PAIR:1:AAAA":      ErrNotPairing,
	} {
		if _, _, err := Decode(text); !errors.Is(err, want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
