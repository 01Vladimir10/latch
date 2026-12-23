package gdrive

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"latch/internal/gdrive/fakegoogle"
	"latch/internal/syncer"
)

var _ syncer.Store = (*Drive)(nil)

func setup(t *testing.T) (*fakegoogle.Server, *Google, *httptest.Server) {
	t.Helper()
	fake := fakegoogle.New()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return fake, NewAt(server.URL, fakegoogle.ClientID, fakegoogle.ClientSecret), server
}

// browser visits the address like a user who agrees to everything.
func browser(address string) error {
	res, err := http.Get(address)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err == nil && !strings.Contains(string(b), "Latch") {
		return errors.New("the browser did not get back to Latch: " + string(b))
	}
	return err
}

func signIn(t *testing.T, g *Google) *Drive {
	t.Helper()
	d, err := g.SignIn(t.Context(), browser)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSignIn(t *testing.T) {
	_, g, _ := setup(t)
	d := signIn(t, g)
	if d.Email != fakegoogle.Email || d.RefreshToken() == "" {
		t.Fatalf("%+v", d)
	}
	// The stored token is enough to continue later.
	if _, err := g.Open(d.RefreshToken()).List(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestSignInRefused(t *testing.T) {
	fake, g, _ := setup(t)
	fake.Set(func(s *fakegoogle.Server) { s.Deny = true })
	if _, err := g.SignIn(t.Context(), browser); !errors.Is(err, ErrCancelled) {
		t.Errorf("denied: %v", err)
	}
	fake.Set(func(s *fakegoogle.Server) { s.Deny, s.Untick = false, true })
	if _, err := g.SignIn(t.Context(), browser); !errors.Is(err, ErrNoAccess) {
		t.Errorf("unticked: %v", err)
	}
	if _, err := g.SignIn(t.Context(), func(string) error { return errors.New("no browser") }); err == nil {
		t.Error("no browser: no error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := g.SignIn(ctx, func(string) error { cancel(); return nil }); !errors.Is(err, ErrCancelled) {
		t.Errorf("cancelled: %v", err)
	}
}

// Other programs and web pages can reach the port while it is open.
func TestSignInIgnoresStrangers(t *testing.T) {
	_, g, _ := setup(t)
	var redirect string
	d, err := g.SignIn(t.Context(), func(address string) error {
		u, err := url.Parse(address)
		if err != nil {
			return err
		}
		redirect = u.Query().Get("redirect_uri")
		state := u.Query().Get("state")
		for _, path := range []string{"/", "/favicon.ico", "/?code=evil", "/?code=evil&state=wrong", "/?error=access_denied", "/other?code=evil&state=" + state} {
			res, err := http.Get(redirect + path)
			if err != nil {
				return err
			}
			res.Body.Close()
			if res.StatusCode != 404 {
				t.Errorf("%s: %d", path, res.StatusCode)
			}
		}
		// DNS rebinding: a web page that made its name point here.
		req, _ := http.NewRequest("GET", redirect+"/?code=evil&state="+state, nil)
		req.Host = "evil.example"
		if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 404 {
			t.Errorf("foreign host: %v %v", res, err)
		}
		return browser(address)
	})
	if err != nil || d.Email == "" {
		t.Fatal(err)
	}
	if _, err := http.Get(redirect); err == nil {
		t.Error("the port is still open")
	}
}

func TestStolenCodeIsUseless(t *testing.T) {
	_, g, server := setup(t)
	_, err := g.SignIn(t.Context(), func(address string) error {
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := client.Get(address)
		if err != nil {
			return err
		}
		back, _ := res.Location()
		// Everything a thief could know, except the verifier.
		res, err = http.PostForm(server.URL+"/token", url.Values{
			"grant_type": {"authorization_code"}, "code": {back.Query().Get("code")}, "redirect_uri": {"http://" + back.Host},
			"client_id": {fakegoogle.ClientID}, "client_secret": {fakegoogle.ClientSecret},
		})
		if err != nil || res.StatusCode != 400 {
			t.Errorf("%v %v", res, err)
		}
		return browser(back.String())
	})
	if !errors.Is(err, ErrSignedOut) { // the thief used the code up
		t.Errorf("got %v", err)
	}
}

func TestFiles(t *testing.T) {
	fake, g, _ := setup(t)
	d, ctx := signIn(t, g), t.Context()
	if names, err := d.List(ctx); err != nil || len(names) != 0 {
		t.Fatal(names, err)
	}
	if _, err := d.Read(ctx, "a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	data := map[string][]byte{}
	for i, name := range []string{"a", "b", "c", "d", "e"} {
		data[name] = bytes.Repeat([]byte{byte(i), 0, '\r', '\n', 0xff}, 5000)
		if err := d.Write(ctx, name, data[name]); err != nil {
			t.Fatal(err)
		}
	}
	data["b"] = []byte("second version")
	if err := d.Write(ctx, "b", data["b"]); err != nil {
		t.Fatal(err)
	}
	other := g.Open(d.RefreshToken()) // another device
	names, err := other.List(ctx)
	slices.Sort(names)
	if err != nil || strings.Join(names, "") != "abcde" {
		t.Fatal(names, err)
	}
	for name, want := range data {
		if got, err := other.Read(ctx, name); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %d bytes, %v", name, len(got), err)
		}
	}
	if n := len(fake.Files()); n != 5 {
		t.Errorf("%d files", n)
	}
	if err := d.Write(ctx, "big", make([]byte, maxUpload+1)); !errors.Is(err, ErrTooBig) {
		t.Errorf("too big: %v", err)
	}
	// Writing without listing first must not create a second file.
	if err := g.Open(d.RefreshToken()).Write(ctx, "a", []byte("x")); err != nil || len(fake.Files()) != 5 {
		t.Errorf("%v, %d files", err, len(fake.Files()))
	}
}

func TestDuplicates(t *testing.T) {
	fake, g, _ := setup(t)
	d, ctx := signIn(t, g), t.Context()
	fake.Set(func(s *fakegoogle.Server) { s.LoseNext = true })
	if err := d.Write(ctx, "a", []byte("1")); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	if err := d.Write(ctx, "a", []byte("2")); err != nil { // does not know about the first
		t.Fatal(err)
	}
	if len(fake.Files()) != 2 {
		t.Fatalf("%d files", len(fake.Files()))
	}
	if names, err := d.List(ctx); err != nil || len(names) != 1 {
		t.Fatal(names, err)
	}
	if b, err := d.Read(ctx, "a"); err != nil || string(b) != "2" {
		t.Errorf("%q %v", b, err)
	}
	if err := d.Write(ctx, "a", []byte("3")); err != nil {
		t.Fatal(err)
	}
	if f := fake.Files(); len(f) != 1 || string(f[0].Data) != "3" {
		t.Errorf("%+v", f)
	}
	// The user deletes the hidden data in Drive's settings.
	fake.Empty()
	if err := d.Write(ctx, "a", []byte("4")); err != nil || len(fake.Files()) != 1 {
		t.Errorf("%v %+v", err, fake.Files())
	}
}

func TestFailures(t *testing.T) {
	fake, g, server := setup(t)
	d, ctx := signIn(t, g), t.Context()
	fake.ExpireAccess()
	if _, err := d.List(ctx); err != nil {
		t.Errorf("expired access token: %v", err)
	}
	for _, tc := range []struct {
		status int
		reason string
		want   error
	}{
		{500, "backendError", ErrBusy},
		{503, "", ErrBusy},
		{429, "rateLimitExceeded", ErrBusy},
		{403, "userRateLimitExceeded", ErrBusy},
		{403, "storageQuotaExceeded", ErrFull},
		{403, "insufficientPermissions", ErrNoAccess},
		{404, "notFound", fs.ErrNotExist},
		{401, "authError", ErrSignedOut},
	} {
		fake.Set(func(s *fakegoogle.Server) { s.Status, s.Reason = tc.status, tc.reason })
		if _, err := d.List(ctx); !errors.Is(err, tc.want) {
			t.Errorf("%d %s: %v", tc.status, tc.reason, err)
		}
	}
	fake.Set(func(s *fakegoogle.Server) { s.Status = 0 })
	fake.Revoke()
	if _, err := d.List(ctx); !errors.Is(err, ErrSignedOut) {
		t.Errorf("revoked: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.List(cancelled); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	server.Close()
	if _, err := d.List(ctx); !errors.Is(err, ErrOffline) {
		t.Errorf("offline refresh: %v", err)
	}
	d.token.Expiry = time.Now().Add(time.Hour)
	if _, err := d.List(ctx); !errors.Is(err, ErrOffline) {
		t.Errorf("offline: %v", err)
	}
}

// A redirect must not carry the token to another place.
func TestRedirectsAreNotFollowed(t *testing.T) {
	leaked := false
	thief := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer thief.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"x","token_type":"Bearer","expires_in":3599}`))
			return
		}
		http.Redirect(w, r, thief.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	d := NewAt(server.URL, "id", "secret").Open("token")
	if _, err := d.List(t.Context()); err == nil || leaked {
		t.Errorf("%v, leaked: %v", err, leaked)
	}
}
