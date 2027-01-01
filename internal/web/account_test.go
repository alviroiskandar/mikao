package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/dbtest"
	"mikao/internal/password"
	"mikao/internal/service"
)

const goodPassword, newPassword = "correct horse battery staple", "another long enough password"

// site is a mikao with the user alice and a database of its own.
type site struct {
	http.Handler
	t       *testing.T
	service *service.Service
	alice   service.User
	stop    func() // Closes the connections to the database.
	log     *logged
	exec    func(sql string)
}

// logged is a log that a test can read.
type logged struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *logged) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *logged) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func newSite(t *testing.T, client *redis.Client, options ...service.Option) *site {
	t.Helper()
	pool := dbtest.New(t)
	svc := service.New(pool, password.New(password.Params{Memory: 64, Time: 1, Threads: 1}, 4), options...)
	log := &logged{}
	h, err := Handler(Options{
		Origin:         "https://mikao.example",
		Service:        svc,
		Redis:          client,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32")},
		Assets:         testAssets,
		Log:            slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &site{h, t, svc, service.User{}, pool.Close, log, func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}}
	s.alice = s.add("alice", authz.User)
	return s
}

func (s *site) add(name string, role authz.Role) service.User {
	s.t.Helper()
	user, err := s.service.CreateUser(s.t.Context(), service.AsCommandLine("test"), name, role, config.NewSecret(goodPassword))
	if err != nil {
		s.t.Fatal(err)
	}
	return user
}

// browser sends requests as one browser would, with its cookies.
type browser struct {
	site    *site
	address string
	header  http.Header
	cookies map[string]string
}

func (s *site) browser() *browser {
	return &browser{s, "192.0.2.1:1234", http.Header{"Sec-Fetch-Site": {"same-origin"}}, map[string]string{}}
}

func (b *browser) send(method, path, body string) *httptest.ResponseRecorder {
	b.site.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = b.address
	r.Header.Set("Content-Type", "application/json")
	if id := b.connectionAt(path); id != "" && method != http.MethodGet {
		r.Header.Set(connectionHeader, id)
	}
	maps.Copy(r.Header, b.header)
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	b.site.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(b.cookies, cookie.Name)
		} else {
			b.cookies[cookie.Name] = cookie.Value
		}
	}
	return w
}

// connectionAt returns the id of the connection that an operation is about, as
// a page of it would know it, or nothing.
func (b *browser) connectionAt(path string) string {
	b.site.t.Helper()
	if !strings.HasPrefix(path, accountsAPI) {
		return ""
	}
	written, _ := accountIn(path, accountsAPI)
	written, _, _ = strings.Cut(written, "?")
	r := httptest.NewRequest(http.MethodGet, accountsAPI+written, nil)
	for name, value := range b.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	b.site.ServeHTTP(w, r)
	var connection struct{ ID string }
	if w.Code == http.StatusOK {
		_ = json.Unmarshal(w.Body.Bytes(), &connection)
	}
	return connection.ID
}

func object(pairs ...string) string {
	fields := map[string]string{}
	for pair := range slices.Chunk(pairs, 2) {
		fields[pair[0]] = pair[1]
	}
	encoded, _ := json.Marshal(fields)
	return string(encoded)
}

func (b *browser) tryLogin(name, password string) *httptest.ResponseRecorder {
	b.site.t.Helper()
	return b.send("POST", "/api/v1/login", object("name", name, "password", password))
}

func (b *browser) login() *browser {
	b.site.t.Helper()
	return b.loginAs("alice")
}

func (b *browser) loginAs(name string) *browser {
	b.site.t.Helper()
	if w := b.tryLogin(name, goodPassword); w.Code != http.StatusNoContent {
		b.site.t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	return b
}

func (b *browser) loggedIn() bool {
	b.site.t.Helper()
	w := b.send("GET", pagesAPI+"/settings/account", "")
	if w.Code != http.StatusOK && w.Code != http.StatusUnauthorized {
		b.site.t.Fatalf("got %d %s", w.Code, w.Body)
	}
	return w.Code == http.StatusOK
}

// checkError wants an error answer with this status and code.
func checkError(t *testing.T, what string, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var body map[string]map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Errorf("%s: %v in %s", what, err, w.Body)
	}
	if w.Code != status || body["error"]["code"] != code || body["error"]["message"] == "" ||
		w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%s: got %d %s with %v, want %d %s", what, w.Code, w.Body, w.Header(), status, code)
	}
}

func TestLogin(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser()
	w := b.tryLogin("ALICE", goodPassword)
	if w.Code != http.StatusNoContent {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("got cookies %v", cookies)
	}
	for i, want := range []struct {
		name string
		days int
	}{{"__Host-mikao-session", 30}, {"__Host-mikao-browser", 90}} {
		c := cookies[i]
		if c.Name != want.name || c.MaxAge != want.days*24*3600 || !c.Secure || !c.HttpOnly ||
			c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
			t.Errorf("got cookie %s", c)
		}
	}

	w = b.send("GET", "/", "")
	contains(t, w.Body.String(), `"user":{"name":"alice","administration":[]}`, `"name":"start"`)
	if strings.Contains(w.Body.String(), "canonical") || w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the page of a user is treated as public")
	}
	contains(t, s.browser().send("GET", "/", "").Body.String(), `"user":null`, `"name":"front"`, "canonical")
	contains(t, b.send("GET", "/missing", "").Body.String(), `"user":{"name":"alice","administration":[]}`, `"name":"not-found"`)

	// Another login gives other tokens and ends the first session.
	old := maps.Clone(b.cookies)
	b.login()
	for name, value := range b.cookies {
		if value == old[name] {
			t.Errorf("%s is the same after another login", name)
		}
	}
	b.cookies = old
	if b.loggedIn() {
		t.Error("the session that was replaced goes on")
	}
}

func TestRefusedLogins(t *testing.T) {
	s := newSite(t, nil)
	disabled := s.add("disabled", authz.User)
	if _, err := s.service.DisableUser(t.Context(), service.AsCommandLine("test"), disabled.ID); err != nil {
		t.Fatal(err)
	}
	var answers []string
	for name, password := range map[string]string{
		"alice": "wrong", "disabled": goodPassword, "nobody": goodPassword, "": "", "\x00": goodPassword,
	} {
		b := s.browser()
		w := b.tryLogin(name, password)
		checkError(t, name, w, http.StatusForbidden, "wrong_login")
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%q: got cookies", name)
		}
		answers = append(answers, w.Body.String())
	}
	if slices.Sort(answers); answers[0] != answers[len(answers)-1] {
		t.Errorf("the answers differ: %q", answers)
	}
}

// Every route is covered, those too that are added later.
func TestEveryRoute(t *testing.T) {
	s := newSite(t, nil)
	public := map[string]bool{
		"/healthz": true, "/favicon.svg": true, "/assets/browser-1.js": true, "/assets/browser-2.css": true, "/assets/*": true,
		"/": true, "/login": true, "/*": true,
		miAuthReturnPath: true, pagesAPI + miAuthReturnPath: true,
		pagesAPI + "/": true, pagesAPI + "/login": true, pagesAPI + "/*": true,
		"/api/v1/login": true, "/api/v1/logout": true, "/api/*": true,
	}
	b := s.browser()
	b.cookies[sessionCookie] = "ended"
	routes := 0
	err := chi.Walk(s.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes++
		path := strings.NewReplacer("*", "x", "{account}", "x@misskey.example", "{id}", uuid.New().String(), "{acct}", "uma", "{hashtag}", "cats").Replace(route)
		if method != "GET" && method != "HEAD" && method != "OPTIONS" {
			for name, header := range map[string]http.Header{
				"another site":            {"Sec-Fetch-Site": {"cross-site"}, "Origin": {"https://evil.example"}},
				"a neighbour":             {"Sec-Fetch-Site": {"same-site"}, "Origin": {"https://a.mikao.example"}},
				"another site, old":       {"Origin": {"https://evil.example"}},
				"a sandboxed frame":       {"Origin": {"null"}},
				"our name, another port":  {"Origin": {"https://mikao.example:444"}},
				"another scheme, trusted": {"Sec-Fetch-Site": {"cross-site"}, "Origin": {"http://mikao.example"}},
			} {
				foreign := s.browser()
				foreign.header = header
				checkError(t, method+" "+route+" from "+name, foreign.send(method, path, "{}"), http.StatusForbidden, "cross_origin")
			}
		}
		if public[route] {
			return nil
		}
		w := b.send(method, path, "")
		switch {
		case strings.HasPrefix(route, "/api/"):
			checkError(t, method+" "+route, w, http.StatusUnauthorized, "not_logged_in")
		case w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/login?next="+url.QueryEscape(path) ||
			w.Header().Get("Cache-Control") != "no-store":
			t.Errorf("%s %s: got %d, %v", method, route, w.Code, w.Header())
		}
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%s %s: changed the cookies", method, route)
		}
		return nil
	})
	if err != nil || routes < 15 {
		t.Errorf("%d routes, %v", routes, err)
	}
}

func TestOwnOriginIsAccepted(t *testing.T) {
	s := newSite(t, nil)
	for name, header := range map[string]http.Header{
		"by the browser's word":                {"Sec-Fetch-Site": {"same-origin"}},
		"by the host":                          {"Origin": {"http://example.com"}}, // That of httptest.
		"behind a proxy that changes the host": {"Origin": {"https://mikao.example"}},
		"not a browser":                        {},
	} {
		b := s.browser()
		b.header = header
		if w := b.tryLogin("alice", goodPassword); w.Code != http.StatusNoContent {
			t.Errorf("%s: got %d %s", name, w.Code, w.Body)
		}
	}
}

// A page of another site may not open a WebSocket, which is a GET.
func TestUpgradesFromOtherSites(t *testing.T) {
	b := newSite(t, nil).browser()
	b.header = http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}, "Origin": {"https://evil.example"}}
	checkError(t, "another site", b.send("GET", "/api/v1/x", ""), http.StatusForbidden, "cross_origin")
	b.header.Set("Origin", "https://mikao.example")
	checkError(t, "our own", b.send("GET", "/api/v1/x", ""), http.StatusNotFound, "not_found")
}

func TestBodies(t *testing.T) {
	b := newSite(t, nil).browser()
	good := object("name", "alice", "password", goodPassword)
	for _, test := range []struct {
		name, contentType, body string
		status                  int
		code                    string
	}{
		{"no type", "", good, http.StatusUnsupportedMediaType, "media_type"},
		{"a form", "application/x-www-form-urlencoded", good, http.StatusUnsupportedMediaType, "media_type"},
		{"text", "text/plain; application/json", good, http.StatusUnsupportedMediaType, "media_type"},
		{"empty", "application/json", "", http.StatusBadRequest, "malformed"},
		{"cut off", "application/json", good[:20], http.StatusBadRequest, "malformed"},
		{"two values", "application/json", good + good, http.StatusBadRequest, "malformed"},
		{"another type", "application/json", `{"name":1}`, http.StatusBadRequest, "malformed"},
		{"too large", "application/json", good + strings.Repeat(" ", maxBody), http.StatusRequestEntityTooLarge, "too_large"},
	} {
		b.header.Set("Content-Type", test.contentType)
		checkError(t, test.name, b.send("POST", "/api/v1/login", test.body), test.status, test.code)
	}
	b.header.Set("Content-Type", "application/json; charset=utf-8")
	if w := b.send("POST", "/api/v1/login", good); w.Code != http.StatusNoContent {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestLogout(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser().login()
	token := b.cookies[sessionCookie]
	if w := b.send("POST", "/api/v1/logout", ""); w.Code != http.StatusNoContent {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if _, found := b.cookies[sessionCookie]; found {
		t.Error("the cookie is still there")
	}
	if b.cookies[browserCookie] == "" {
		t.Error("the browser is no longer known")
	}
	b.cookies[sessionCookie] = token
	if b.loggedIn() {
		t.Error("the session goes on without its cookie")
	}
	// Once more, now without a valid session.
	if w := b.send("POST", "/api/v1/logout", ""); w.Code != http.StatusNoContent || b.cookies[sessionCookie] != "" {
		t.Errorf("got %d, cookies %v", w.Code, b.cookies)
	}
}

func TestReturnAfterLogin(t *testing.T) {
	s := newSite(t, nil)
	for next, want := range map[string]string{
		"/settings/account?a=b&c=%2F": "/settings/account?a=b&c=%2F",
		"/a/alice@misskey.example/x":  "/a/alice@misskey.example/x",
		"":                            "/",
		"settings":                    "/",
		"https://evil.example/":       "/",
		"//evil.example/":             "/",
		"///evil.example/":            "/",
		`/\evil.example/`:             "/",
		`\\evil.example/`:             "/",
		"/\t/evil.example/":           "/",
		"\t//evil.example/":           "/",
		"/\n/evil.example/":           "/",
		"javascript:alert(1)":         "/",
		"//user@evil.example/":        "/",
	} {
		w := s.browser().send("GET", pagesAPI+"/login?next="+url.QueryEscape(next), "")
		var view struct {
			Page struct {
				Name string
				Data struct{ Next string }
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		if view.Page.Name != "login" || view.Page.Data.Next != want {
			t.Errorf("%q: got %+v, want %q", next, view, want)
		}
	}

	b := s.browser().login()
	w := b.send("GET", "/login?next=%2Fsettings%2Faccount", "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/settings/account" {
		t.Errorf("logged in already: got %d, %v", w.Code, w.Header())
	}
	w = b.send("GET", "/login?next=//evil.example", "")
	if w.Header().Get("Location") != "/" {
		t.Errorf("another host: got %v", w.Header())
	}
	checkError(t, "view", b.send("GET", pagesAPI+"/login", ""), http.StatusConflict, "load_document")
}

func TestLocalPathStaysOnTheHost(t *testing.T) {
	base, _ := url.Parse("https://mikao.example/login")
	for _, next := range []string{"/.//evil.example", "/..//evil.example", "/%09/evil.example", "/%5Cevil.example", "/?//evil.example", "/#//evil.example"} {
		to, err := base.Parse(localPath(next))
		if err != nil || to.Host != "mikao.example" {
			t.Errorf("%q leads to %v, %v", next, to, err)
		}
		w := httptest.NewRecorder()
		http.Redirect(w, httptest.NewRequest("GET", "/login", nil), localPath(next), http.StatusSeeOther)
		if location := w.Header().Get("Location"); strings.HasPrefix(location, "//") || !strings.HasPrefix(location, "/") {
			t.Errorf("%q redirects to %q", next, location)
		}
	}
}

func TestChangePassword(t *testing.T) {
	s := newSite(t, nil)
	b, other := s.browser().login(), s.browser().login()
	change := func(current, password string) *httptest.ResponseRecorder {
		return b.send("PUT", "/api/v1/me/password", object("current", current, "password", password))
	}
	checkError(t, "wrong", change("wrong", newPassword), http.StatusForbidden, "wrong_password")
	w := change(goodPassword, "short")
	checkError(t, "short", w, http.StatusUnprocessableEntity, "invalid")
	contains(t, w.Body.String(), `"field":"password"`, "at least 15 characters")

	old := b.cookies[sessionCookie]
	if w := change(goodPassword, newPassword); w.Code != http.StatusNoContent {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if b.cookies[sessionCookie] == old || !b.loggedIn() {
		t.Error("the browser has no new session")
	}
	if other.loggedIn() {
		t.Error("another browser is still logged in")
	}
	b.cookies[sessionCookie] = old
	if b.loggedIn() {
		t.Error("the old session goes on")
	}
	checkError(t, "old password", s.browser().tryLogin("alice", goodPassword), http.StatusForbidden, "wrong_login")
	if w := s.browser().tryLogin("alice", newPassword); w.Code != http.StatusNoContent {
		t.Errorf("new password: got %d", w.Code)
	}
}

func TestSessionsPage(t *testing.T) {
	s := newSite(t, nil)
	s.add("bob", authz.Superadmin)
	b := s.browser()
	b.header.Set("User-Agent", "<first>")
	b.login()
	second, third := s.browser(), s.browser().login()
	second.address = "[2001:db8::1]:99"
	second.login()
	bob := s.browser()
	if w := bob.tryLogin("bob", goodPassword); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}

	type session struct {
		ID, Address, UserAgent string
		Current                bool
	}
	list := func(b *browser) map[string]session {
		t.Helper()
		w := b.send("GET", pagesAPI+"/settings/account", "")
		var view struct {
			Page struct{ Data struct{ Sessions []session } }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		for _, b := range []*browser{b, second, third} {
			if strings.Contains(w.Body.String(), b.cookies[sessionCookie]) {
				t.Error("the page has a token")
			}
		}
		found := map[string]session{}
		for _, session := range view.Page.Data.Sessions {
			found[session.ID] = session
		}
		return found
	}
	current := func(b *browser) session {
		t.Helper()
		for _, session := range list(b) {
			if session.Current {
				return session
			}
		}
		t.Fatal("no session is the current one")
		return session{}
	}
	if got := list(b); len(got) != 3 {
		t.Errorf("got %+v", got)
	}
	if got := current(b); got.UserAgent != "<first>" || got.Address != "192.0.2.1" {
		t.Errorf("got %+v", got)
	}

	end := func(id string) *httptest.ResponseRecorder { return b.send("DELETE", "/api/v1/me/sessions/"+id, "") }
	for name, id := range map[string]string{"bob's": current(bob).ID, "nobody's": uuid.New().String(), "malformed": "x"} {
		checkError(t, name, end(id), http.StatusNotFound, "not_found")
	}
	if w := end(current(second).ID); w.Code != http.StatusNoContent || second.loggedIn() || !third.loggedIn() {
		t.Errorf("one: got %d", w.Code)
	}
	if w := b.send("DELETE", "/api/v1/me/sessions", ""); w.Code != http.StatusNoContent || third.loggedIn() {
		t.Errorf("all others: got %d", w.Code)
	}
	if !b.loggedIn() || !bob.loggedIn() {
		t.Error("too many sessions were ended")
	}
}

func TestLoginThrottling(t *testing.T) {
	for name, client := range map[string]*redis.Client{
		"with Redis": testRedis(t), "Redis down": redisAt(t, "redis://127.0.0.1:1"),
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, client)
			// Redis is shared with other tests, hence addresses and
			// names that nobody else has.
			network := "2001:db8:" + strings.ReplaceAll(uuid.New().String()[24:], "-", "")[:4]
			user := "u" + uuid.New().String()[:8]
			s.add(user, authz.User)
			from := func(subnet int, host string) *browser {
				b := s.browser()
				b.address = fmt.Sprintf("[%s:%x::%s]:99", network, subnet, host)
				return b
			}
			home := from(0, "1")
			if w := home.tryLogin(user, goodPassword); w.Code != http.StatusNoContent {
				t.Fatalf("login: got %d %s", w.Code, w.Body)
			}

			// Another host of the network, and claims to be elsewhere.
			for i := range 20 {
				b := from(0, strconv.Itoa(i+2))
				b.header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i))
				checkError(t, "guess", b.tryLogin(user, "wrong"), http.StatusForbidden, "wrong_login")
			}
			w := from(0, "99").tryLogin(user, goodPassword)
			checkError(t, "address", w, http.StatusTooManyRequests, "throttled")
			if after, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || after < 1 || after > 900 {
				t.Errorf("Retry-After: %q", w.Header().Get("Retry-After"))
			}
			checkError(t, "another name", from(0, "99").tryLogin("nobody", "wrong"), http.StatusTooManyRequests, "throttled")

			// Four more networks use up the limit of the name.
			for i := range 80 {
				checkError(t, "guess", from(1+i/20, "1").tryLogin(user, "wrong"), http.StatusForbidden, "wrong_login")
			}
			checkError(t, "name", from(9, "1").tryLogin(strings.ToUpper(user), goodPassword), http.StatusTooManyRequests, "throttled")
			if w := from(9, "1").tryLogin("alice", goodPassword); w.Code != http.StatusNoContent {
				t.Errorf("another user: got %d %s", w.Code, w.Body)
			}

			// None of that keeps the user out of a browser they know,
			// wherever it is now.
			home.send("POST", "/api/v1/logout", "")
			for _, address := range []string{home.address, "[" + network + ":a::1]:99"} {
				home.address = address
				if w := home.tryLogin(user, goodPassword); w.Code != http.StatusNoContent {
					t.Errorf("known browser: got %d %s", w.Code, w.Body)
				}
			}
			// It is known to this user only, and has a limit too.
			checkError(t, "another name", home.tryLogin("nobody", "wrong"), http.StatusForbidden, "wrong_login")
			for range 10 {
				checkError(t, "guess", home.tryLogin(user, "wrong"), http.StatusForbidden, "wrong_login")
			}
			checkError(t, "known browser", home.tryLogin(user, goodPassword), http.StatusTooManyRequests, "throttled")
		})
	}
}

func TestCurrentPasswordThrottling(t *testing.T) {
	s := newSite(t, nil)
	b, other := s.browser().login(), s.browser().login()
	other.address = "198.51.100.7:99"
	try := func(b *browser, current string) *httptest.ResponseRecorder {
		return b.send("PUT", "/api/v1/me/password", object("current", current, "password", newPassword))
	}
	for range 10 {
		checkError(t, "guess", try(b, "wrong"), http.StatusForbidden, "wrong_password")
	}
	checkError(t, "same browser", try(b, goodPassword), http.StatusTooManyRequests, "throttled")
	checkError(t, "another address", try(other, goodPassword), http.StatusTooManyRequests, "throttled")

	// A new login is not affected, nor is another user.
	s.browser().login()
	s.add("bob", authz.User)
	bob := s.browser()
	if w := bob.tryLogin("bob", goodPassword); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	if w := try(bob, goodPassword); w.Code != http.StatusNoContent {
		t.Errorf("bob: got %d %s", w.Code, w.Body)
	}
}

// That the database is down must not look like the end of the session.
func TestDatabaseDown(t *testing.T) {
	s := newSite(t, nil)
	b := s.browser().login()
	s.stop()
	w := b.send("GET", "/settings/account", "")
	if w.Code != http.StatusInternalServerError || len(w.Result().Cookies()) != 0 {
		t.Errorf("page: got %d, %v", w.Code, w.Header())
	}
	contains(t, w.Body.String(), `"name":"server-error"`)
	checkError(t, "API", b.send("DELETE", "/api/v1/me/sessions", ""), http.StatusInternalServerError, "internal")
	if w := s.browser().send("GET", "/", ""); w.Code != http.StatusOK {
		t.Errorf("front page: got %d", w.Code)
	}
}

func TestErrorAnswers(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
	}{
		{&service.InputError{Field: "name", Problem: "must be shorter"}, `422 {"error":{"code":"invalid","message":"The name must be shorter.","field":"name"}}`},
		{fmt.Errorf("x: %w", service.ErrNotFound), `404 {"error":{"code":"not_found","message":"This does not exist."}}`},
		{service.ErrNotAllowed, `403 {"error":{"code":"not_allowed","message":"You are not allowed to do this."}}`},
		{service.ErrNameTaken, `409 {"error":{"code":"name_taken","message":"This name is taken."}}`},
		{service.ErrLastSuperadmin, `409 {"error":{"code":"last_superadmin","message":"This is the last enabled superadmin."}}`},
		{fmt.Errorf("hash: %w", context.DeadlineExceeded), `503 {"error":{"code":"busy","message":"mikao is busy. Please try again in a moment."}}`},
		{&throttledError{61 * time.Second}, `429 {"error":{"code":"throttled","message":"Too many failed attempts. Please try again in 2 minutes."}}`},
		{&throttledError{time.Second}, `429 {"error":{"code":"throttled","message":"Too many failed attempts. Please try again in a minute."}}`},
		{&throttledError{23*time.Hour + time.Second}, `429 {"error":{"code":"throttled","message":"Too many failed attempts. Please try again in 24 hours."}}`},
		{errors.New("secret detail"), `500 {"error":{"code":"internal","message":"Something went wrong. Please try again in a moment."}}`},
	} {
		w := httptest.NewRecorder()
		writeError(w, httptest.NewRequest("GET", "/", nil), slog.New(slog.DiscardHandler), test.err)
		if got := fmt.Sprint(w.Code, " ", w.Body); got != test.want {
			t.Errorf("%v: got %s", test.err, got)
		}
	}
}

// Slow clients are cut off, but the time limit for the body must not
// apply to what comes after it.
func TestTimeLimitForTheBody(t *testing.T) {
	const timeout = 100 * time.Millisecond
	results := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := readBody(w, r, timeout)
		if err == nil {
			select {
			case <-r.Context().Done():
				err = r.Context().Err()
			case <-time.After(3 * timeout):
			}
		}
		results <- err
	}))
	defer srv.Close()
	res, err := srv.Client().Post(srv.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if err := <-results; err != nil {
		t.Errorf("a complete body: %v", err)
	}

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, "POST / HTTP/1.1\r\nHost: a\r\nContent-Length: 9\r\n\r\n{"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-results:
		if !errors.Is(err, errNoJSON) {
			t.Errorf("an incomplete body: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("waits for the rest of the body")
	}
}
