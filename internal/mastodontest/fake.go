package mastodontest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Fake answers like Mastodon for connecting accounts, reading with them,
// notifications, following and posting. As that does, it gives an application the same
// token again for the same user and scopes, as long as that is valid, and
// refuses what the scopes of a token do not allow.
type Fake struct {
	// URL is that of the server, and Host its part after the scheme.
	URL, Host string

	mu       sync.Mutex
	software string
	api      int
	issuer   string
	accounts map[string]FakeAccount // by name
	apps     map[string]*fakeApp    // by client id
	codes    map[string]*fakeGrant
	tokens   map[string]*fakeGrant
	failures map[string]int // the status, by path
	unclear  map[string]int // the same for those that do what they are asked to
	before   map[string]func()
	calls    []string
	secrets  map[string]bool
	reads    fakeReads
	follows  fakeFollows
	writes   fakeWrites
	streams  fakeStreams
	// viewer is the name of the account that asks.
	viewer string
}

// FakeAccount is an account of a Fake.
type FakeAccount struct {
	ID, Username, DisplayName string
	// Forbidden ones are suspended or the like.
	Forbidden bool
}

type fakeApp struct {
	id, secret, redirect string
	scopes               []string
}

// fakeGrant is what a code or a token stands for.
type fakeGrant struct {
	app       *fakeApp
	name      string // of the account
	scopes    []string
	challenge string
}

// NewFake starts a Fake that ends with the test.
func NewFake(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{
		software: "mastodon", api: 12, accounts: map[string]FakeAccount{}, apps: map[string]*fakeApp{},
		codes: map[string]*fakeGrant{}, tokens: map[string]*fakeGrant{}, failures: map[string]int{}, unclear: map[string]int{}, before: map[string]func(){}, secrets: map[string]bool{},
		reads:   fakeReads{users: map[string]*FakeUser{}, ids: map[string]string{}, feeds: object{"local": "public", "remote": "public"}},
		follows: fakeFollows{markers: map[string]int{}},
		writes: fakeWrites{
			keys: map[string]string{}, files: map[string]*FakeFile{}, favourites: map[string]bool{},
			emojis:      []object{},
			preferences: object{"posting:default:visibility": "public", "posting:default:sensitive": false, "posting:default:language": "en"},
			limits:      defaultLimits(),
		},
	}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	f.URL, f.Host = server.URL, strings.TrimPrefix(server.URL, "http://")
	f.issuer = f.URL + "/"
	return f
}

// SetServer changes what the server says it runs, the number of its API and
// its address, unless that is empty.
func (f *Fake) SetServer(software string, api int, issuer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.software, f.api = software, api
	if issuer != "" {
		f.issuer = issuer
	}
}

// SetAccount changes an account, or makes one. Without, an account has the id
// "1" and is called as whoever approves.
func (f *Fake) SetAccount(name string, a FakeAccount) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts[name] = a
}

// Fail makes a path answer with a status, or as usual if that is 0.
func (f *Fake) Fail(path string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[path] = status
}

// FailAfter makes a path answer with a status after it has done what it was
// asked to, or as usual if that is 0.
func (f *Fake) FailAfter(path string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unclear[path] = status
}

// Before has call run once, before the next answer from a path.
func (f *Fake) Before(path string, call func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before[path] = call
}

// ForgetApps makes the server begin anew: it knows no application and no
// token any more.
func (f *Fake) ForgetApps() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.apps)
	clear(f.codes)
	clear(f.tokens)
}

// Tokens returns those that are valid.
func (f *Fake) Tokens() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	tokens := []string{}
	for token := range f.tokens {
		tokens = append(tokens, token)
	}
	return tokens
}

// Revoke makes a token invalid.
func (f *Fake) Revoke(token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tokens, token)
	f.endStreamsOf(token)
}

// Calls returns the paths asked for since the last time, with the method before
// them if that changes something for an account.
func (f *Fake) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

// Secrets returns all that nobody but mikao and the server should ever know:
// tokens, codes, their verifiers and the secrets of applications. The server
// repeats those of a request in its errors.
func (f *Fake) Secrets() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Collect(maps.Keys(f.secrets))
}

// Approve does what a user does who approves on the page of an authorizeURL,
// and returns where the server sends the browser. For an application without
// a page, that is a URL which has only the code.
func (f *Fake) Approve(t testing.TB, username, authorizeURL string) url.Values {
	t.Helper()
	u, err := url.Parse(authorizeURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	app := f.apps[q.Get("client_id")]
	scopes := strings.Fields(q.Get("scope"))
	switch {
	case u.Scheme+"://"+u.Host != f.URL || u.Path != "/oauth/authorize" || q.Get("response_type") != "code":
		t.Fatalf("this is no page for approving: %s", u.Path)
	case app == nil:
		t.Fatal("the application is not known")
	case q.Get("redirect_uri") != app.redirect:
		t.Fatalf("got the address %q, want %q", q.Get("redirect_uri"), app.redirect)
	case slices.ContainsFunc(scopes, func(scope string) bool { return !slices.Contains(app.scopes, scope) }):
		t.Fatalf("the application may not have the scopes %v", scopes)
	case q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "":
		t.Fatal("there is no challenge")
	}
	code := "code-" + rand.Text()
	f.codes[code] = &fakeGrant{app, username, scopes, q.Get("code_challenge")}
	back, err := url.Parse(app.redirect)
	if err != nil {
		t.Fatal(err)
	}
	values := back.Query()
	values.Set("code", code)
	if state := q.Get("state"); state != "" {
		values.Set("state", state)
	}
	return values
}

// ServeHTTP implements http.Handler.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	call := r.URL.Path
	if r.Method != http.MethodGet && isRead(call) {
		call = r.Method + " " + call
	}
	f.calls = append(f.calls, call)
	before := f.before[r.URL.Path]
	delete(f.before, r.URL.Path)
	f.mu.Unlock()
	if before != nil {
		before()
	}
	if r.URL.Path == "/api/v1/streaming" {
		f.serveStream(w, r)
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(status int, value any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	var quoted []string
	for _, name := range []string{"token", "client_secret", "code", "code_verifier"} {
		if value := r.PostFormValue(name); value != "" && value != "none" {
			f.secrets[value] = true
			quoted = append(quoted, value)
		}
	}
	refuse := func(status int, code string) {
		answer(status, object{"error": code, "error_description": strings.Join(quoted, " ")})
	}
	if status := f.failures[r.URL.Path]; status != 0 {
		answer(status, object{"error": strings.Join(quoted, " ")})
		return
	}
	switch r.URL.Path {
	case "/nodeinfo/2.0":
		answer(200, object{"software": object{"name": f.software, "version": "5.0.4"}})
	case "/api/v2/instance":
		answer(200, object{
			"domain": "accounts.example", "version": "5.0.4", "api_versions": object{"mastodon": f.api},
			"configuration": f.configuration(),
		})
	case "/api/v1/custom_emojis":
		answer(200, f.writes.emojis)
	case "/.well-known/oauth-authorization-server":
		answer(200, object{"issuer": f.issuer})
	case "/api/v1/apps":
		app := &fakeApp{
			"client-" + rand.Text(), "secret-" + rand.Text(), r.PostFormValue("redirect_uris"), strings.Fields(r.PostFormValue("scopes")),
		}
		f.apps[app.id] = app
		answer(200, object{"client_id": app.id, "client_secret": app.secret})
	case "/oauth/token":
		app, grant := f.app(r), f.codes[r.PostFormValue("code")]
		challenge := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		switch {
		case app == nil:
			refuse(401, "invalid_client")
		case grant == nil || grant.app != app || r.PostFormValue("redirect_uri") != app.redirect ||
			grant.challenge != base64.RawURLEncoding.EncodeToString(challenge[:]):
			refuse(400, "invalid_grant")
		default:
			delete(f.codes, r.PostFormValue("code"))
			answer(200, object{"access_token": f.tokenFor(grant), "scope": strings.Join(grant.scopes, " ")})
		}
	case "/oauth/revoke":
		app := f.app(r)
		grant := f.tokens[r.PostFormValue("token")]
		if app == nil || grant != nil && grant.app != app {
			refuse(403, "unauthorized_client")
			return
		}
		delete(f.tokens, r.PostFormValue("token"))
		f.endStreamsOf(r.PostFormValue("token"))
		answer(200, object{})
	case "/api/v1/accounts/verify_credentials":
		grant := f.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if grant == nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Doorkeeper", error="invalid_token"`)
			answer(401, object{"error": "x"})
			return
		}
		a := f.account(grant.name)
		if a.Forbidden {
			answer(403, object{"error": "x"})
			return
		}
		answer(200, object{
			"id": a.ID, "username": a.Username, "acct": a.Username, "display_name": a.DisplayName,
			"source": object{"follow_requests_count": len(f.follows.requests)},
		})
	default:
		if isRead(r.URL.Path) {
			status, found := f.read(w, r)
			if unclear := f.unclear[r.URL.Path]; unclear != 0 {
				answer(unclear, object{"error": "x"})
				return
			}
			if status != 0 {
				answer(status, found)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("<html>"))
	}
}

// app returns the application that a request proves to be, or nil.
func (f *Fake) app(r *http.Request) *fakeApp {
	if app := f.apps[r.PostFormValue("client_id")]; app != nil && app.secret == r.PostFormValue("client_secret") {
		return app
	}
	return nil
}

func (f *Fake) tokenFor(grant *fakeGrant) string {
	for token, other := range f.tokens {
		if other.app == grant.app && other.name == grant.name && slices.Equal(other.scopes, grant.scopes) {
			return token
		}
	}
	token := "token_-" + rand.Text()
	f.tokens[token] = grant
	f.secrets[token] = true
	return token
}

func (f *Fake) account(name string) FakeAccount {
	if a, ok := f.accounts[name]; ok {
		return a
	}
	return FakeAccount{ID: "1", Username: name}
}
