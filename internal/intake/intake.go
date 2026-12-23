// Package intake turns scanned, pasted and typed setup codes into accounts.
package intake

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"latch/internal/otp"
	"latch/internal/vault"
)

const maxPending = 5000

// Intake collects scanned accounts until the user chooses which to add.
type Intake struct {
	vault *vault.Vault

	mu       sync.Mutex
	pending  []candidate
	batches  map[int32]map[int]bool // parts seen of each Google Authenticator export
	batch    int32
	batchLen int
	skipped  int
}

type candidate struct {
	key  string
	cred *otp.Credential
}

func New(v *vault.Vault) *Intake { return &Intake{vault: v} }

// Manual is the "enter a setup key" form.
type Manual struct {
	Issuer    string `json:"issuer"`
	Account   string `json:"account"`
	Secret    string `json:"secret"`
	Type      string `json:"type"`
	Algorithm string `json:"algorithm"`
	Digits    int    `json:"digits"`
	Period    int    `json:"period"`
	Counter   uint64 `json:"counter"`
}

// AddManual adds an account from a typed setup key and returns its ID.
func (in *Intake) AddManual(m Manual) (string, error) {
	secret, err := otp.DecodeSecret(m.Secret)
	if err != nil {
		return "", err
	}
	defer clear(secret)
	c := &otp.Credential{
		Type: otp.Type(m.Type), Issuer: m.Issuer, Account: m.Account, Secret: secret,
		Algorithm: otp.Algorithm(m.Algorithm), Digits: m.Digits, Period: m.Period, Counter: m.Counter,
	}
	if c.Type == otp.HOTP {
		c.Period = 0
	} else {
		c.Counter = 0
	}
	if err := c.Validate(); err != nil {
		return "", err
	}
	if in.vault.HasCredential(c) {
		return "", errors.New("you already have an account with this setup key")
	}
	ids, err := in.vault.Add(vault.NewEntry{Credential: c, Details: vault.Details{Issuer: m.Issuer, Account: m.Account}})
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// Preview describes a scanned account before it is added.
type Preview struct {
	Key       string `json:"key"`
	Issuer    string `json:"issuer"`
	Account   string `json:"account"`
	Type      string `json:"type"`
	Duplicate bool   `json:"duplicate"`
}

// Result is everything scanned since the dialog was opened.
type Result struct {
	Found     bool      `json:"found"` // whether this particular scan contained setup codes
	Accounts  []Preview `json:"accounts"`
	Skipped   int       `json:"skipped"`
	BatchGot  int       `json:"batchGot"` // Google Authenticator exports span several codes
	BatchSize int       `json:"batchSize"`
}

// Ingest reads the texts of scanned codes. If strict is set, finding no setup
// code is an error.
func (in *Intake) Ingest(texts []string, strict bool) (Result, error) {
	if !in.vault.Unlocked() {
		return Result{}, vault.ErrLocked
	}
	var creds []*otp.Credential
	var firstErr error
	found := false
	in.mu.Lock()
	for _, t := range texts {
		if otp.IsMigrationURI(t) {
			b, err := otp.ParseMigrationURI(t)
			if err != nil {
				firstErr = errors.Join(firstErr, err)
				continue
			}
			found = true
			if in.batches == nil {
				in.batches = map[int32]map[int]bool{}
			}
			if in.batches[b.ID] == nil {
				in.batches[b.ID] = map[int]bool{}
			}
			if !in.batches[b.ID][b.Index] {
				in.batches[b.ID][b.Index] = true
				in.skipped += b.Skipped
			}
			in.batch, in.batchLen = b.ID, b.Size
			creds = append(creds, b.Credentials...)
			continue
		}
		c, err := otp.ParseURI(t)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		found = true
		creds = append(creds, c)
	}
	for _, c := range creds {
		dup := false
		for _, p := range in.pending {
			if p.cred.URI() == c.URI() {
				dup = true
				break
			}
		}
		if !dup && len(in.pending) < maxPending {
			in.pending = append(in.pending, candidate{key: fmt.Sprint(len(in.pending)), cred: c})
		}
	}
	pending := append([]candidate(nil), in.pending...)
	res := Result{Found: found, Accounts: []Preview{}, Skipped: in.skipped, BatchGot: len(in.batches[in.batch]), BatchSize: in.batchLen}
	in.mu.Unlock()
	if !in.vault.Unlocked() { // locked while we were decoding
		in.Discard()
		return Result{}, vault.ErrLocked
	}

	if !found && strict {
		if firstErr == nil {
			firstErr = otp.ErrNotOTP
		}
		return Result{}, firstErr
	}
	for _, p := range pending {
		res.Accounts = append(res.Accounts, Preview{
			Key: p.key, Issuer: p.cred.Issuer, Account: p.cred.Account, Type: string(p.cred.Type),
			Duplicate: in.vault.HasCredential(p.cred),
		})
	}
	return res, nil
}

// Add adds the chosen scanned accounts and returns their IDs.
func (in *Intake) Add(keys []string) ([]string, error) {
	chosen := map[string]bool{}
	for _, k := range keys {
		chosen[k] = true
	}
	var items []vault.NewEntry
	in.mu.Lock()
	for _, p := range in.pending {
		if !chosen[p.key] {
			continue
		}
		d := vault.Details{Issuer: p.cred.Issuer, Account: p.cred.Account}
		if strings.TrimSpace(d.Issuer+d.Account) == "" {
			d.Issuer = "Unnamed account"
		}
		items = append(items, vault.NewEntry{Credential: p.cred, Details: d})
	}
	in.mu.Unlock()
	if len(items) == 0 {
		return nil, errors.New("choose at least one account")
	}
	ids, err := in.vault.Add(items...)
	if err != nil {
		return nil, err
	}
	in.Discard()
	return ids, nil
}

// Discard forgets everything scanned so far.
func (in *Intake) Discard() {
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, p := range in.pending {
		clear(p.cred.Secret)
	}
	in.pending, in.batches, in.batch, in.batchLen, in.skipped = nil, nil, 0, 0, 0
}
