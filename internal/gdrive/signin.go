package gdrive

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"html"
	"net"
	"net/http"
	"time"

	"golang.org/x/oauth2"
)

const signInTimeout = 5 * time.Minute

type answer struct {
	code string
	err  error
}

// SignIn asks the user for access. open must show the address in the user's
// browser. This is the flow Google and RFC 8252 prescribe for desktop apps:
// the browser returns to a port on this computer that is open only meanwhile,
// and PKCE makes the returned code useless to any other program.
func (g *Google) SignIn(ctx context.Context, open func(url string) error) (*Drive, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("Latch could not wait for the browser's answer")
	}
	host := listener.Addr().String()
	config := g.config
	config.RedirectURL = "http://" + host
	state, verifier := rand.Text(), oauth2.GenerateVerifier()

	answers := make(chan answer, 1)
	server := &http.Server{
		Handler:           callback(host, state, answers),
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		// Let the browser receive the final page first.
		closing, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if server.Shutdown(closing) != nil {
			_ = server.Close()
		}
	}()

	if err := open(config.AuthCodeURL(state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.AccessTypeOffline,
		// Without this Google hands out a refresh token only the first time.
		oauth2.SetAuthURLParam("prompt", "consent select_account"),
	)); err != nil {
		return nil, errors.New("your browser could not be opened")
	}

	timeout := time.NewTimer(signInTimeout)
	defer timeout.Stop()
	var got answer
	select {
	case got = <-answers:
	case <-timeout.C:
		return nil, ErrTimeout
	case <-ctx.Done():
		return nil, ErrCancelled
	}
	if got.err != nil {
		return nil, got.err
	}
	tok, err := config.Exchange(g.context(ctx), got.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, tokenError(ctx, err)
	}
	return g.grant(ctx, tok)
}

// callback answers the browser when it returns from Google. Any web page or
// program can send requests here, so all but the expected one are ignored.
func callback(host, state string, answers chan<- answer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.Host != host || r.URL.Path != "/" ||
			subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			http.NotFound(w, r)
			return
		}
		got, heading, text := answer{code: q.Get("code")}, "Almost done", "Go back to Latch to continue. You can close this tab."
		if got.code == "" {
			got.err = ErrCancelled
			if q.Get("error") != "access_denied" {
				got.err = errors.New("Google did not complete the sign-in (" + clip(q.Get("error")) + ")")
			}
			heading, text = "Not signed in", "Nothing was changed. You can close this tab and try again in Latch."
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Connection", "close")
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Latch</title><style>
:root{color-scheme:light dark}body{font:16px/1.5 system-ui,sans-serif;display:grid;place-content:center;height:90vh;margin:0;text-align:center}
h1{font-size:24px;margin:0 0 8px}p{margin:0;opacity:.7}</style><h1>` + html.EscapeString(heading) + `</h1><p>` + html.EscapeString(text) + `</p></html>`))
		select {
		case answers <- got:
		default: // already answered
		}
	})
}
