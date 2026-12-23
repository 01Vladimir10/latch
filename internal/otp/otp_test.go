package otp

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/url"
	"strings"
	"testing"
	"time"
)

// RFC 4226, Appendix D.
func TestHOTPVectors(t *testing.T) {
	want := []string{"755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"}
	for i, w := range want {
		if got := Generate([]byte("12345678901234567890"), uint64(i), 6, SHA1); got != w {
			t.Errorf("counter %d: got %s want %s", i, got, w)
		}
	}
}

// RFC 6238, Appendix B (with the per-hash seeds from the erratum).
func TestTOTPVectors(t *testing.T) {
	seed := func(n int) []byte { return []byte(strings.Repeat("1234567890", 7)[:n]) }
	seeds := map[Algorithm][]byte{SHA1: seed(20), SHA256: seed(32), SHA512: seed(64)}
	cases := []struct {
		at   int64
		want map[Algorithm]string
	}{
		{59, map[Algorithm]string{SHA1: "94287082", SHA256: "46119246", SHA512: "90693936"}},
		{1111111109, map[Algorithm]string{SHA1: "07081804", SHA256: "68084774", SHA512: "25091201"}},
		{1111111111, map[Algorithm]string{SHA1: "14050471", SHA256: "67062674", SHA512: "99943326"}},
		{1234567890, map[Algorithm]string{SHA1: "89005924", SHA256: "91819424", SHA512: "93441116"}},
		{2000000000, map[Algorithm]string{SHA1: "69279037", SHA256: "90698825", SHA512: "38618901"}},
		{20000000000, map[Algorithm]string{SHA1: "65353130", SHA256: "77737706", SHA512: "47863826"}},
	}
	for _, tc := range cases {
		for alg, want := range tc.want {
			c := Credential{Type: TOTP, Secret: seeds[alg], Algorithm: alg, Digits: 8, Period: 30}
			if got := c.CodeAt(time.Unix(tc.at, 0)); got != want {
				t.Errorf("%s @%d: got %s want %s", alg, tc.at, got, want)
			}
		}
	}
}

func TestDecodeSecret(t *testing.T) {
	want := []byte("Hello!\xde\xad\xbe\xef")
	for _, s := range []string{"JBSWY3DPEHPK3PXP", "jbsw y3dp ehpk 3pxp", "JBSW-Y3DP-EHPK-3PXP", " JBSWY3DPEHPK3PXP=== "} {
		got, err := DecodeSecret(s)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%q: got %x, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "   ", "====", "A", "JBSWY3DPEHPK3PX1", "JBSWY3DP!", "AAA", "ÄÖ"} {
		if got, err := DecodeSecret(s); err == nil {
			t.Errorf("%q: expected an error, got %x", s, got)
		}
	}
}

func TestParseURI(t *testing.T) {
	cases := []struct {
		uri             string
		issuer, account string
		typ             Type
		alg             Algorithm
		digits, period  int
		counter         uint64
	}{
		{"otpauth://totp/GitHub:me@example.com?secret=JBSWY3DPEHPK3PXP&issuer=GitHub", "GitHub", "me@example.com", TOTP, SHA1, 6, 30, 0},
		{"otpauth://totp/ACME%20Co:john.doe%40email.com?secret=JBSWY3DPEHPK3PXP&issuer=ACME%20Co&algorithm=SHA256&digits=8&period=60", "ACME Co", "john.doe@email.com", TOTP, SHA256, 8, 60, 0},
		{"otpauth://totp/Example%3A%20alice?secret=JBSWY3DPEHPK3PXP", "Example", "alice", TOTP, SHA1, 6, 30, 0},
		{"otpauth://totp/alice?secret=JBSWY3DPEHPK3PXP&issuer=Example", "Example", "alice", TOTP, SHA1, 6, 30, 0},
		{"otpauth://totp/alice?secret=JBSWY3DPEHPK3PXP", "", "alice", TOTP, SHA1, 6, 30, 0},
		{"OTPAUTH://HOTP/X:bob?secret=jbswy3dpehpk3pxp&counter=42&algorithm=sha512", "X", "bob", HOTP, SHA512, 6, 0, 42},
	}
	for _, tc := range cases {
		c, err := ParseURI(tc.uri)
		if err != nil {
			t.Errorf("%s: %v", tc.uri, err)
			continue
		}
		if c.Issuer != tc.issuer || c.Account != tc.account || c.Type != tc.typ || c.Algorithm != tc.alg ||
			c.Digits != tc.digits || c.Period != tc.period || c.Counter != tc.counter {
			t.Errorf("%s: got %+v", tc.uri, c)
		}
	}
	for _, bad := range []string{
		"", "hello", "https://example.com", "otpauth://totp/x", "otpauth://totp/x?secret=", "otpauth://totp/x?secret=1",
		"otpauth://push/x?secret=JBSWY3DPEHPK3PXP", "otpauth://totp/x?secret=JBSWY3DPEHPK3PXP&digits=99",
		"otpauth://totp/x?secret=JBSWY3DPEHPK3PXP&period=0", "otpauth://totp/x?secret=JBSWY3DPEHPK3PXP&period=-5",
		"otpauth://totp/x?secret=JBSWY3DPEHPK3PXP&algorithm=MD5", "otpauth://hotp/x?secret=JBSWY3DPEHPK3PXP&counter=-1",
	} {
		if c, err := ParseURI(bad); err == nil {
			t.Errorf("%q: expected an error, got %+v", bad, c)
		}
	}
}

func TestURIRoundTrip(t *testing.T) {
	for _, c := range []*Credential{
		{TOTP, "Ünï & Co: 100%", "a+b/c?d#e@x.com", []byte("some secret bytes"), SHA256, 8, 45, 0},
		{HOTP, "", "only-account", []byte{0, 1, 2, 255}, SHA512, 7, 0, 1 << 40},
		{TOTP, "Issuer only", "", []byte("x"), SHA1, 6, 30, 0},
	} {
		got, err := ParseURI(c.URI())
		if err != nil {
			t.Fatalf("%s: %v", c.URI(), err)
		}
		if got.URI() != c.URI() || !bytes.Equal(got.Secret, c.Secret) {
			t.Errorf("round trip changed\n%s\n%s", c.URI(), got.URI())
		}
	}
}

func pbBytes(num int, b []byte) []byte {
	out := binary.AppendUvarint(nil, uint64(num<<3|2))
	out = binary.AppendUvarint(out, uint64(len(b)))
	return append(out, b...)
}
func pbInt(num int, v uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, uint64(num<<3)), v)
}
func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func TestMigration(t *testing.T) {
	msg := cat(
		pbBytes(1, cat(pbBytes(1, []byte("secret-1")), pbBytes(2, []byte("GitHub:octo")), pbBytes(3, []byte("GitHub")), pbInt(4, 1), pbInt(5, 1), pbInt(6, 2))),
		pbBytes(1, cat(pbBytes(1, []byte("secret-2")), pbBytes(2, []byte("bob")), pbInt(4, 2), pbInt(5, 2), pbInt(6, 1), pbInt(7, 9))),
		pbBytes(1, cat(pbBytes(1, []byte("secret-3")), pbBytes(2, []byte("md5")), pbInt(4, 4), pbInt(6, 2))),
		pbInt(2, 1), pbInt(3, 3), pbInt(4, 1), pbInt(5, uint64(0xffffffffffffff85)), // negative id, sign-extended
	)
	b64 := base64.StdEncoding.EncodeToString(msg)
	for _, data := range []string{url.QueryEscape(b64), b64, strings.TrimRight(b64, "=")} {
		b, err := ParseMigrationURI("otpauth-migration://offline?data=" + data)
		if err != nil {
			t.Fatal(err)
		}
		if b.Size != 3 || b.Index != 1 || b.ID != -123 || b.Skipped != 1 || len(b.Credentials) != 2 {
			t.Fatalf("unexpected batch %+v", b)
		}
		one, two := b.Credentials[0], b.Credentials[1]
		if one.Issuer != "GitHub" || one.Account != "octo" || one.Type != TOTP || one.Digits != 6 || string(one.Secret) != "secret-1" {
			t.Errorf("first: %+v", one)
		}
		if two.Account != "bob" || two.Type != HOTP || two.Digits != 8 || two.Algorithm != SHA256 || two.Counter != 9 {
			t.Errorf("second: %+v", two)
		}
	}
	for i := 1; i < len(msg); i++ { // truncation must never panic
		_, _ = parseMigrationPayload(msg[:i])
	}
}

// A real export string published in the documentation of several open-source
// decoders for this format.
func TestMigrationKnownSample(t *testing.T) {
	b, err := ParseMigrationURI("otpauth-migration://offline?data=CjEKCkhlbGxvId6tvu8SGEV4YW1wbGU6YWxpY2VAZ29vZ2xlLmNvbRoHRXhhbXBsZTAC")
	if err != nil {
		t.Fatal(err)
	}
	c := b.Credentials[0]
	if c.Issuer != "Example" || c.Account != "alice@google.com" || EncodeSecret(c.Secret) != "JBSWY3DPEHPK3PXP" {
		t.Errorf("got %+v", c)
	}
}

func FuzzParseURI(f *testing.F) {
	f.Add("otpauth://totp/GitHub:me?secret=JBSWY3DPEHPK3PXP&issuer=GitHub")
	f.Add("otpauth://hotp/a?secret=AA&counter=1")
	f.Fuzz(func(t *testing.T, s string) {
		if c, err := ParseURI(s); err == nil {
			_ = c.CodeAt(time.Unix(1, 0))
			if _, err := ParseURI(c.URI()); err != nil {
				t.Fatalf("re-parse of %q failed: %v", c.URI(), err)
			}
		}
	})
}

func FuzzMigration(f *testing.F) {
	f.Add([]byte{0x0a, 0x03, 0x0a, 0x01, 0x41})
	f.Fuzz(func(t *testing.T, b []byte) {
		if batch, err := parseMigrationPayload(b); err == nil {
			for _, c := range batch.Credentials {
				_ = c.CodeAt(time.Unix(1, 0))
			}
		}
	})
}
