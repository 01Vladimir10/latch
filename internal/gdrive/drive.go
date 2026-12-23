package gdrive

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sync"

	"golang.org/x/oauth2"
)

const (
	maxDownload = 32 << 20
	maxUpload   = 5 << 20 // Google's limit for uploads in one request
)

// Drive is the application folder of a signed-in user. It implements
// syncer.Store.
type Drive struct {
	Email string // only known right after SignIn

	google  *Google
	refresh string
	source  TokenSource // instead of refresh, if set

	mu    sync.Mutex
	token *oauth2.Token // short-lived, only ever in memory

	// Drive identifies files by ID and allows several with the same name.
	// IDs per name as of the last List, latest first.
	files map[string][]string
}

// RefreshToken is what Google.Open needs to continue later.
func (d *Drive) RefreshToken() string { return d.refresh }

// access returns a valid access token, a new one if renew is set.
func (d *Drive) access(ctx context.Context, renew bool) (*oauth2.Token, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !renew && d.token.Valid() {
		return d.token, nil
	}
	if d.source != nil {
		// The system keeps the sign-in and hands out short-lived tokens.
		access, err := d.source(ctx, renew)
		if err != nil {
			return nil, err
		}
		return &oauth2.Token{AccessToken: access, TokenType: "Bearer"}, nil
	}
	g := d.google
	tok, err := g.config.TokenSource(g.context(ctx), &oauth2.Token{RefreshToken: d.refresh}).Token()
	if err != nil {
		return nil, tokenError(ctx, err)
	}
	d.token = tok
	return tok, nil
}

type notFound struct{ error }

func (notFound) Unwrap() error { return fs.ErrNotExist }

func (d *Drive) do(ctx context.Context, method, address, contentType string, body []byte) ([]byte, error) {
	for renewed := false; ; renewed = true {
		tok, err := d.access(ctx, renewed)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		tok.SetAuthHeader(req)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		res, err := d.google.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrOffline
		}
		b, err := readAll(res.Body)
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusUnauthorized && !renewed:
			continue // expired early or withdrawn: refreshing tells which
		case res.StatusCode == http.StatusNotFound:
			return nil, notFound{apiError(res.StatusCode, b)}
		case res.StatusCode < 200 || res.StatusCode > 299:
			return nil, apiError(res.StatusCode, b)
		case err == ErrTooBig:
			return nil, err
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err != nil:
			return nil, ErrOffline
		}
		return b, nil
	}
}

func (d *Drive) fileURL(id string) string {
	return d.google.api + "/drive/v3/files/" + url.PathEscape(id)
}

// List returns the names of all files in the folder.
func (d *Drive) List(ctx context.Context) ([]string, error) {
	files := map[string][]string{}
	var names []string
	for page, more := "", true; more; more = page != "" {
		q := url.Values{
			"spaces":   {"appDataFolder"},
			"fields":   {"nextPageToken,files(id,name)"},
			"orderBy":  {"modifiedTime desc"},
			"pageSize": {"1000"},
		}
		if page != "" {
			q.Set("pageToken", page)
		}
		b, err := d.do(ctx, http.MethodGet, d.google.api+"/drive/v3/files?"+q.Encode(), "", nil)
		if err != nil {
			return nil, err
		}
		var list struct {
			Next  string `json:"nextPageToken"`
			Files []struct{ ID, Name string }
		}
		if json.Unmarshal(b, &list) != nil || list.Next != "" && list.Next == page {
			return nil, ErrBusy
		}
		for _, f := range list.Files {
			if files[f.Name] == nil {
				names = append(names, f.Name)
			}
			files[f.Name] = append(files[f.Name], f.ID)
		}
		page = list.Next
	}
	d.files = files
	return names, nil
}

// Read downloads the latest file with that name.
func (d *Drive) Read(ctx context.Context, name string) ([]byte, error) {
	ids := d.files[name]
	if len(ids) == 0 {
		return nil, fs.ErrNotExist
	}
	return d.do(ctx, http.MethodGet, d.fileURL(ids[0])+"?alt=media", "", nil)
}

// Write replaces or creates a file. Uploads take effect as a whole or not at
// all.
func (d *Drive) Write(ctx context.Context, name string, data []byte) error {
	if len(data) > maxUpload {
		return ErrTooBig
	}
	if d.files == nil {
		if _, err := d.List(ctx); err != nil {
			return err
		}
	}
	if ids := d.files[name]; len(ids) > 0 {
		_, err := d.do(ctx, http.MethodPatch, d.google.api+"/upload/drive/v3/files/"+url.PathEscape(ids[0])+"?uploadType=media&fields=id",
			"application/octet-stream", data)
		if err == nil {
			// Extra copies are left when Drive stores a new file but its
			// answer gets lost. Nobody reads them; a failure here is harmless.
			for _, id := range ids[1:] {
				_, _ = d.do(ctx, http.MethodDelete, d.fileURL(id), "", nil)
			}
			d.files[name] = ids[:1]
			return nil
		}
		if _, gone := err.(notFound); !gone {
			return err
		}
	}
	return d.create(ctx, name, data)
}

func (d *Drive) create(ctx context.Context, name string, data []byte) error {
	meta, err := json.Marshal(map[string]any{"name": name, "parents": []string{"appDataFolder"}})
	if err != nil {
		return err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, part := range []struct {
		kind    string
		content []byte
	}{{"application/json; charset=UTF-8", meta}, {"application/octet-stream", data}} {
		p, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {part.kind}})
		if err != nil {
			return err
		}
		if _, err := p.Write(part.content); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	b, err := d.do(ctx, http.MethodPost, d.google.api+"/upload/drive/v3/files?uploadType=multipart&fields=id",
		"multipart/related; boundary="+w.Boundary(), body.Bytes())
	if err != nil {
		return err
	}
	var created struct{ ID string }
	if json.Unmarshal(b, &created) != nil || created.ID == "" {
		d.files = nil // unknown state: look again next time
		return ErrBusy
	}
	d.files[name] = []string{created.ID}
	return nil
}
