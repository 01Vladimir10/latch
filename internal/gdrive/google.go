// Package gdrive keeps sync files in the hidden application folder of the
// user's Google Drive. Signing in happens in the user's own browser, so Latch
// never sees the Google password, and the permission it asks for covers
// nothing but that folder.
package gdrive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// scope gives access to the application's own hidden folder and nothing else.
const scope = "https://www.googleapis.com/auth/drive.appdata"

var (
	ErrSignedOut = errors.New("Google no longer accepts this sign-in")
	ErrNoAccess  = errors.New("Latch was not allowed to use its folder in Google Drive — sign in again and tick that permission")
	ErrCancelled = errors.New("the Google sign-in was cancelled")
	ErrTimeout   = errors.New("the Google sign-in took too long — try again")
	ErrOffline   = errors.New("Google could not be reached — check your internet connection")
	ErrBusy      = errors.New("Google Drive is not available right now")
	ErrFull      = errors.New("your Google Drive is full")
	ErrTooBig    = errors.New("there is too much data to sync")
)

// Google identifies this application to Google.
type Google struct {
	config oauth2.Config
	api    string
	http   *http.Client
}

// New uses the real Google. For a desktop app the "secret" is not a secret:
// it ships with every copy, and Google treats it that way.
func New(clientID, clientSecret string) *Google {
	return newGoogle(clientID, clientSecret, "https://www.googleapis.com", oauth2.Endpoint{
		AuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL: "https://oauth2.googleapis.com/token",
	})
}

// NewAt uses a stand-in for Google at base. Only for tests.
func NewAt(base, clientID, clientSecret string) *Google {
	return newGoogle(clientID, clientSecret, base, oauth2.Endpoint{AuthURL: base + "/auth", TokenURL: base + "/token"})
}

func newGoogle(id, secret, api string, endpoint oauth2.Endpoint) *Google {
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	return &Google{
		config: oauth2.Config{ClientID: id, ClientSecret: secret, Endpoint: endpoint, Scopes: []string{scope}},
		api:    api,
		http: &http.Client{
			Timeout: time.Minute,
			// Neither API redirects. Following one could hand a token to
			// somebody else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (g *Google) context(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, g.http)
}

// Open continues an earlier sign-in.
func (g *Google) Open(refreshToken string) *Drive { return &Drive{google: g, refresh: refreshToken} }

// TokenSource returns an access token for the folder. If renew is set, Google
// has just refused the previous one.
type TokenSource func(ctx context.Context, renew bool) (string, error)

// OpenWith uses a sign-in that the operating system looks after, as on
// Android.
func (g *Google) OpenWith(source TokenSource) *Drive { return &Drive{google: g, source: source} }

// grant turns a token response into a signed-in Drive.
func (g *Google) grant(ctx context.Context, tok *oauth2.Token) (*Drive, error) {
	// The consent page lets people untick permissions.
	granted, _ := tok.Extra("scope").(string)
	if !slices.Contains(strings.Fields(granted), scope) {
		return nil, ErrNoAccess
	}
	if tok.RefreshToken == "" {
		return nil, errors.New("Google did not allow Latch to stay signed in — try again")
	}
	d := g.Open(tok.RefreshToken)
	d.token = tok
	if err := d.Identify(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

// Identify looks up whose Drive this is and sets Email.
func (d *Drive) Identify(ctx context.Context) error {
	var about struct {
		User struct {
			Email string `json:"emailAddress"`
		} `json:"user"`
	}
	b, err := d.do(ctx, http.MethodGet, d.google.api+"/drive/v3/about?fields=user(emailAddress)", "", nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &about); err != nil {
		return ErrBusy
	}
	d.Email = about.User.Email
	return nil
}

// tokenError translates failures of the token endpoint.
func tokenError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var refused *oauth2.RetrieveError
	switch {
	case !errors.As(err, &refused):
		return ErrOffline
	case refused.ErrorCode == "invalid_grant":
		return ErrSignedOut
	case refused.ErrorCode == "" || refused.Response != nil && refused.Response.StatusCode >= 500:
		return ErrBusy
	}
	return fmt.Errorf("Google refused the sign-in (%s)", clip(refused.ErrorCode))
}

// apiError translates an error response of the Drive API.
func apiError(status int, body []byte) error {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	reason := ""
	if len(e.Error.Errors) > 0 {
		reason = e.Error.Errors[0].Reason
	}
	switch {
	case status == http.StatusUnauthorized:
		return ErrSignedOut
	case status == http.StatusTooManyRequests, status >= 500, strings.Contains(strings.ToLower(reason), "ratelimit"):
		return ErrBusy
	case reason == "storageQuotaExceeded":
		return ErrFull
	case reason == "insufficientPermissions", reason == "insufficientScopes":
		return ErrNoAccess
	case e.Error.Message != "":
		return fmt.Errorf("Google Drive answered: %s", clip(e.Error.Message))
	}
	return fmt.Errorf("Google Drive answered with status %d", status)
}

func clip(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}

func readAll(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxDownload+1))
	if err == nil && len(b) > maxDownload {
		return nil, ErrTooBig
	}
	return b, err
}
