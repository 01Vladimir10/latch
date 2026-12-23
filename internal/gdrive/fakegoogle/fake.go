// Package fakegoogle stands in for Google in tests: OAuth for desktop apps and
// the parts of the Drive API that Latch uses. It is stricter than Google where
// that catches mistakes.
package fakegoogle

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	ClientID     = "fake-client"
	ClientSecret = "fake-secret"
	Scope        = "https://www.googleapis.com/auth/drive.appdata"
	Email        = "someone@example.com"
)

type File struct {
	ID, Name string
	Data     []byte
	modified int
}

type grant struct{ challenge, redirect string }

// Server is a fake Google with a single user.
type Server struct {
	mu      sync.Mutex
	codes   map[string]grant
	refresh map[string]bool
	access  map[string]bool
	files   []*File
	clock   int

	// Behaviour; change through Set.
	Deny     bool   // the user presses Cancel
	Untick   bool   // the user does not grant the folder
	Status   int    // the Drive API answers with this error status
	Reason   string // and this reason
	LoseNext bool   // the next upload is stored but its answer lost
	Requests int
}

func New() *Server {
	return &Server{codes: map[string]grant{}, refresh: map[string]bool{}, access: map[string]bool{}}
}

// Set changes the server while it runs.
func (s *Server) Set(fn func(*Server)) { s.mu.Lock(); defer s.mu.Unlock(); fn(s) }

// Files returns a copy of what is stored.
func (s *Server) Files() []File {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []File
	for _, f := range s.files {
		out = append(out, *f)
	}
	return out
}

// Put stores a file as if another program had done so.
func (s *Server) Put(name string, data []byte) { s.mu.Lock(); defer s.mu.Unlock(); s.put(name, data) }

func (s *Server) put(name string, data []byte) *File {
	s.clock++
	f := &File{ID: rand.Text(), Name: name, Data: data, modified: s.clock}
	s.files = append(s.files, f)
	return f
}

// ExpireAccess invalidates all access tokens before their time.
func (s *Server) ExpireAccess() { s.Set(func(s *Server) { clear(s.access) }) }

// Access returns an access token the way Android's sign-in does, or an empty
// string once the user has withdrawn access.
func (s *Server) Access() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Deny {
		return ""
	}
	token := rand.Text()
	s.access[token] = true
	return token
}

// Revoke is the user removing Latch from their Google account.
func (s *Server) Revoke() { s.Set(func(s *Server) { clear(s.access); clear(s.refresh) }) }

// Empty is the user deleting the hidden application data in Drive's settings.
func (s *Server) Empty() { s.Set(func(s *Server) { s.files = nil }) }

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, reason, message string) {
	reply(w, status, map[string]any{"error": map[string]any{
		"code": status, "message": message, "errors": []any{map[string]any{"reason": reason, "message": message}},
	}})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Requests++
	switch {
	case r.URL.Path == "/auth":
		s.authorize(w, r)
	case r.URL.Path == "/token" && r.Method == http.MethodPost:
		s.token(w, r)
	case strings.HasPrefix(r.URL.Path, "/drive/v3/"), strings.HasPrefix(r.URL.Path, "/upload/drive/v3/"):
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !s.access[token] {
			fail(w, 401, "authError", "Invalid Credentials")
			return
		}
		if s.Status != 0 {
			fail(w, s.Status, s.Reason, "made up failure")
			return
		}
		s.drive(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	for _, ok := range []bool{
		q.Get("client_id") == ClientID, q.Get("response_type") == "code", q.Get("scope") == Scope,
		q.Get("access_type") == "offline", strings.Contains(q.Get("prompt"), "consent"),
		q.Get("code_challenge_method") == "S256", len(q.Get("code_challenge")) == 43, len(q.Get("state")) >= 20,
		q.Get("client_secret") == "", // must never travel through the browser
		err == nil && back.Scheme == "http" && back.Hostname() == "127.0.0.1" && back.Port() != "",
	} {
		if !ok {
			http.Error(w, "Error 400: invalid_request", 400)
			return
		}
	}
	answer := url.Values{"state": {q.Get("state")}}
	if s.Deny {
		answer.Set("error", "access_denied")
	} else {
		code := rand.Text()
		s.codes[code] = grant{q.Get("code_challenge"), q.Get("redirect_uri")}
		answer.Set("code", code)
	}
	back.RawQuery = answer.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	refuse := func(code string) { reply(w, 400, map[string]string{"error": code}) }
	if r.ParseForm() != nil || r.URL.RawQuery != "" {
		refuse("invalid_request")
		return
	}
	f := r.PostForm
	if f.Get("client_id") != ClientID || f.Get("client_secret") != ClientSecret {
		refuse("invalid_client")
		return
	}
	res := map[string]any{"access_token": rand.Text(), "token_type": "Bearer", "expires_in": 3599, "scope": Scope}
	switch f.Get("grant_type") {
	case "authorization_code":
		g, ok := s.codes[f.Get("code")]
		delete(s.codes, f.Get("code")) // single use
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		if !ok || g.redirect != f.Get("redirect_uri") || g.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
			refuse("invalid_grant")
			return
		}
		if s.Untick {
			res["scope"] = "openid"
		}
		token := rand.Text()
		s.refresh[token] = true
		res["refresh_token"] = token
	case "refresh_token":
		if !s.refresh[f.Get("refresh_token")] {
			refuse("invalid_grant")
			return
		}
	default:
		refuse("unsupported_grant_type")
		return
	}
	s.access[res["access_token"].(string)] = true
	reply(w, 200, res)
}

func (s *Server) drive(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	upload := strings.HasPrefix(r.URL.Path, "/upload/")
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/upload"), "/drive/v3/")
	id, one := strings.CutPrefix(path, "files/")
	var file *File
	if one {
		i := slices.IndexFunc(s.files, func(f *File) bool { return f.ID == id })
		if i < 0 {
			fail(w, 404, "notFound", "File not found")
			return
		}
		file = s.files[i]
	}
	switch {
	case path == "about" && r.Method == http.MethodGet && q.Get("fields") != "":
		reply(w, 200, map[string]any{"user": map[string]string{"emailAddress": Email}})

	case path == "files" && r.Method == http.MethodGet && !upload:
		if q.Get("spaces") != "appDataFolder" {
			fail(w, 403, "insufficientPermissions", "only the application folder is allowed")
			return
		}
		sorted := slices.SortedFunc(slices.Values(s.files), func(a, b *File) int { return b.modified - a.modified })
		if q.Get("orderBy") != "modifiedTime desc" {
			slices.Reverse(sorted)
		}
		const size = 2 // tiny pages, so that paging always happens
		start, _ := strconv.Atoi(q.Get("pageToken"))
		list := map[string]any{}
		items := []map[string]string{}
		for i := start; i < len(sorted) && i < start+size; i++ {
			items = append(items, map[string]string{"id": sorted[i].ID, "name": sorted[i].Name})
		}
		if start+size < len(sorted) {
			list["nextPageToken"] = strconv.Itoa(start + size)
		}
		list["files"] = items
		reply(w, 200, list)

	case one && r.Method == http.MethodGet && q.Get("alt") == "media":
		_, _ = w.Write(file.Data)

	case one && r.Method == http.MethodDelete:
		s.files = slices.DeleteFunc(s.files, func(f *File) bool { return f == file })
		w.WriteHeader(204)

	case upload && one && r.Method == http.MethodPatch && q.Get("uploadType") == "media":
		data, err := io.ReadAll(r.Body)
		if err != nil {
			fail(w, 400, "badRequest", err.Error())
			return
		}
		s.clock++
		file.Data, file.modified = data, s.clock
		s.stored(w, file)

	case upload && path == "files" && r.Method == http.MethodPost && q.Get("uploadType") == "multipart":
		name, data, err := parseMultipart(r)
		if err != nil {
			fail(w, 400, "badRequest", err.Error())
			return
		}
		s.stored(w, s.put(name, data))

	default:
		fail(w, 400, "badRequest", r.Method+" "+r.URL.String()+" is not supported by the fake")
	}
}

func (s *Server) stored(w http.ResponseWriter, f *File) {
	if s.LoseNext {
		s.LoseNext = false
		panic(http.ErrAbortHandler)
	}
	reply(w, 200, map[string]string{"id": f.ID})
}

func parseMultipart(r *http.Request) (name string, data []byte, err error) {
	kind, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/related" {
		return "", nil, fmt.Errorf("content type %q", kind)
	}
	mr := multipart.NewReader(r.Body, params["boundary"])
	first, err := mr.NextPart()
	if err != nil {
		return "", nil, err
	}
	var meta struct {
		Name    string
		Parents []string
	}
	if err := json.NewDecoder(first).Decode(&meta); err != nil {
		return "", nil, err
	}
	if meta.Name == "" || !slices.Equal(meta.Parents, []string{"appDataFolder"}) {
		return "", nil, fmt.Errorf("the file would end up in the user's visible Drive")
	}
	second, err := mr.NextPart()
	if err != nil {
		return "", nil, err
	}
	data, err = io.ReadAll(second)
	return meta.Name, data, err
}
