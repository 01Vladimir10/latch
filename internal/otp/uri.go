package otp

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ErrNotOTP is returned for text that is not an OTP setup link at all.
var ErrNotOTP = errors.New("this isn't a two-factor setup code")

// ParseURI parses an otpauth:// URI
// (https://github.com/google/google-authenticator/wiki/Key-Uri-Format).
func ParseURI(raw string) (*Credential, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "otpauth") {
		return nil, ErrNotOTP
	}
	c := &Credential{
		Type:      Type(strings.ToLower(u.Host)),
		Algorithm: SHA1,
		Digits:    DefaultDigits,
		Period:    DefaultPeriod,
	}
	if c.Type != TOTP && c.Type != HOTP {
		return nil, fmt.Errorf("unsupported code type %q", u.Host)
	}

	q := u.Query()
	if c.Secret, err = DecodeSecret(q.Get("secret")); err != nil {
		return nil, err
	}

	// The label is "Issuer:Account" or just "Account". The issuer parameter
	// takes precedence over the label prefix.
	label := strings.TrimSpace(strings.TrimPrefix(u.Path, "/"))
	c.Issuer = strings.TrimSpace(q.Get("issuer"))
	c.Issuer, c.Account = splitLabel(label, c.Issuer)

	if v := q.Get("algorithm"); v != "" {
		if c.Algorithm, err = parseAlgorithm(v); err != nil {
			return nil, err
		}
	}
	if v := q.Get("digits"); v != "" {
		if c.Digits, err = strconv.Atoi(v); err != nil {
			return nil, errors.New("the setup code has an invalid digit count")
		}
	}
	if c.Type == TOTP {
		if v := q.Get("period"); v != "" {
			if c.Period, err = strconv.Atoi(v); err != nil {
				return nil, errors.New("the setup code has an invalid refresh period")
			}
		}
	} else {
		c.Period = 0
		if v := q.Get("counter"); v != "" {
			if c.Counter, err = strconv.ParseUint(v, 10, 64); err != nil {
				return nil, errors.New("the setup code has an invalid counter")
			}
		}
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func splitLabel(label, issuer string) (string, string) {
	if issuer != "" {
		// Strip a redundant "Issuer:" prefix. Any other prefix carries
		// information the user would lose, so it stays part of the account.
		if n := len(issuer); len(label) > n && label[n] == ':' && strings.EqualFold(label[:n], issuer) {
			return issuer, strings.TrimSpace(label[n+1:])
		}
		return issuer, label
	}
	if prefix, rest, ok := strings.Cut(label, ":"); ok {
		return strings.TrimSpace(prefix), strings.TrimSpace(rest)
	}
	return "", label
}

func parseAlgorithm(s string) (Algorithm, error) {
	switch strings.ToUpper(strings.ReplaceAll(s, "-", "")) {
	case "SHA1", "HMACSHA1":
		return SHA1, nil
	case "SHA256", "HMACSHA256":
		return SHA256, nil
	case "SHA512", "HMACSHA512":
		return SHA512, nil
	}
	return "", fmt.Errorf("unsupported algorithm %q", s)
}

// URI renders the credential as an otpauth:// URI that other authenticator
// apps can import.
func (c *Credential) URI() string {
	label := url.PathEscape(c.Account)
	if c.Issuer != "" {
		label = url.PathEscape(c.Issuer) + ":" + label
	}
	q := url.Values{}
	q.Set("secret", EncodeSecret(c.Secret))
	if c.Issuer != "" {
		q.Set("issuer", c.Issuer)
	}
	q.Set("algorithm", string(c.Algorithm))
	q.Set("digits", strconv.Itoa(c.Digits))
	if c.Type == HOTP {
		q.Set("counter", strconv.FormatUint(c.Counter, 10))
	} else {
		q.Set("period", strconv.Itoa(c.Period))
	}
	// Some authenticators do not decode "+" as a space.
	return "otpauth://" + string(c.Type) + "/" + label + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}
