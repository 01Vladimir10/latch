// Package strength judges passwords that protect data others may get hold of.
package strength

import (
	"errors"
	"fmt"

	"github.com/trustelem/zxcvbn"

	"latch/internal/vault"
)

const minScore = 3 // zxcvbn: "safely unguessable"

// Strength rates a prospective password.
type Strength struct {
	Score int    `json:"score"` // 0-4
	OK    bool   `json:"ok"`
	Hint  string `json:"hint"`
}

// Of estimates how hard a password is to guess.
func Of(password string) Strength {
	if len(password) > 256 { // the estimator is super-linear
		return Strength{Score: 4, OK: len(password) <= 1024}
	}
	score := zxcvbn.PasswordStrength(password, []string{"latch", "vault", "password", "otp"}).Score
	s := Strength{Score: score}
	switch n := len([]rune(password)); {
	case n < vault.MinPasswordLen:
		s.Score = min(score, 2)
		s.Hint = fmt.Sprintf("%d more characters needed", vault.MinPasswordLen-n)
		if vault.MinPasswordLen-n == 1 {
			s.Hint = "1 more character needed"
		}
	case score < minScore:
		s.Hint = "Too easy to guess. Try four or more unrelated words."
	default:
		s.OK = true
		s.Hint = map[int]string{3: "Good password", 4: "Excellent password"}[score]
	}
	return s
}

// Require returns an error unless the password is strong enough.
func Require(password string) error {
	if !Of(password).OK {
		return errors.New("choose a stronger password")
	}
	return nil
}
