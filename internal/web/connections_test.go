package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// state returns the state of a connection and who disabled it.
func (s *connectedSite) state(c service.Connection) string {
	s.t.Helper()
	now, err := s.service.GetConnection(s.t.Context(), service.AsCommandLine("test"), c.ID)
	if err != nil {
		return err.Error()
	}
	return strings.TrimSpace(string(now.State) + " " + string(now.DisabledBy))
}

// answer decodes the body of an answer with this status.
func answer(t *testing.T, what string, code int, body []byte, status int) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil || code != status {
		t.Errorf("%s: got %d %s", what, code, body)
	}
	return result
}

func (b *browser) ask(method, path, body string, status int) map[string]any {
	b.site.t.Helper()
	w := b.send(method, path, body)
	return answer(b.site.t, method+" "+path, w.Code, w.Body.Bytes(), status)
}

func TestConnectWithAKey(t *testing.T) {
	s := newConnectedSite(t)
	b := s.browser().login()
	key := s.server.Add(misskeytest.FakeKey{ID: "a", Username: "Ali", Permissions: []string{"read:account"}})
	made := b.ask("POST", "/api/v1/me/connections", object("server", s.server.URL, "key", key), http.StatusCreated)
	if made["account"] != "Ali@"+s.server.Host || made["state"] != "active" {
		t.Errorf("got %v", made)
	}
	view := b.view("/settings/connections", http.StatusOK)
	contains(t, string(view.Page.Data), `"account":"Ali@`+s.server.Host, `"missing":["read:following"`, `"open":true`)
	if strings.Contains(string(view.Page.Data), key) {
		t.Error("the page has the key")
	}

	for name, test := range map[string]struct {
		body   string
		status int
		code   string
	}{
		"again":            {object("server", s.server.URL, "key", key), http.StatusConflict, "already_connected"},
		"login token":      {object("server", s.server.URL, "key", strings.Repeat("a", 16)), http.StatusUnprocessableEntity, "invalid"},
		"no key":           {object("server", s.server.URL), http.StatusUnprocessableEntity, "invalid"},
		"unknown key":      {object("server", s.server.URL, "key", strings.Repeat("a", 32)), http.StatusUnprocessableEntity, "invalid"},
		"internal address": {object("server", "https://postgres", "key", key), http.StatusUnprocessableEntity, "invalid"},
		"no body":          {"", http.StatusBadRequest, "malformed"},
	} {
		w := b.send("POST", "/api/v1/me/connections", test.body)
		checkError(t, name, w, test.status, test.code)
		if strings.Contains(w.Body.String(), key) {
			t.Errorf("%s: the answer has the key", name)
		}
	}
	s.server.SetDown(true)
	checkError(t, "down", b.send("POST", "/api/v1/me/connections", object("server", s.server.URL, "key", key)), http.StatusServiceUnavailable, "server_unavailable")
	if strings.Contains(s.log.String(), key) {
		t.Error("the log has the key")
	}
}

func TestConnectingIsClosed(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	set := func(name, value string) {
		if _, err := s.service.ChangeSetting(t.Context(), service.AsCommandLine("test"), name, value, nil); err != nil {
			t.Fatal(err)
		}
	}
	body := object("server", s.server.URL, "key", s.server.AddKey("bob"))
	set("allowed-servers", "misskey.example.com")
	for _, path := range []string{"/api/v1/me/connections", "/api/v1/me/miauth"} {
		checkError(t, path, b.send("POST", path, body), http.StatusForbidden, "server_not_allowed")
	}
	set("new-connections", "false")
	for _, path := range []string{"/api/v1/me/connections", "/api/v1/me/miauth"} {
		checkError(t, path, b.send("POST", path, body), http.StatusForbidden, "connections_closed")
	}
	contains(t, string(b.view("/settings/connections", http.StatusOK).Page.Data), `"open":false`)
	// An account that is connected may still get another key.
	b.ask("POST", accountsAPI+c.Address()+"/miauth", "", http.StatusOK)
}

func TestTooManyConnections(t *testing.T) {
	s := newConnectedSite(t)
	s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	limit := func(n string) {
		if _, err := s.service.ChangeSetting(t.Context(), service.AsCommandLine("test"), "connections-per-user", n, nil); err != nil {
			t.Fatal(err)
		}
	}
	limit("2")
	contains(t, string(b.view("/settings/connections", http.StatusOK).Page.Data), `"limitReached":null`)
	limit("1")
	contains(t, string(b.view("/settings/connections", http.StatusOK).Page.Data), `"limitReached":1`)
	body := object("server", s.server.URL, "key", s.server.AddKey("bob"))
	for _, path := range []string{"/api/v1/me/connections", "/api/v1/me/miauth"} {
		checkError(t, path, b.send("POST", path, body), http.StatusConflict, "too_many_connections")
	}
}

func TestOwnConnection(t *testing.T) {
	s := newConnectedSite(t)
	c, key := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	path := accountsAPI + c.Address()

	b.ask("POST", path+"/disable", "", http.StatusOK)
	if got := s.state(c); got != "disabled owner" {
		t.Errorf("got %q", got)
	}
	checkError(t, "check", b.send("POST", path+"/check", ""), http.StatusConflict, "connection_disabled")
	b.ask("POST", path+"/enable", "", http.StatusOK)
	s.server.Revoke(key)
	if got := b.ask("POST", path+"/check", "", http.StatusOK); got["state"] != "invalid" {
		t.Errorf("got %v", got)
	}

	checkError(t, "another account", b.send("PUT", path+"/key", object("key", s.server.AddKey("bob"))), http.StatusConflict, "other_account")
	next := s.server.AddKey("ali")
	if got := b.ask("PUT", path+"/key", object("key", next), http.StatusOK); got["state"] != "active" || got["oldKeyRevoked"] != true {
		t.Errorf("got %v", got)
	}
	s.server.Before("i/revoke-token", func() { s.server.SetDown(true) })
	last := s.server.AddKey("ali")
	if got := b.ask("PUT", path+"/key", object("key", last), http.StatusOK); got["oldKeyRevoked"] != false {
		t.Errorf("got %v", got)
	}

	// The server is still down.
	if got := b.ask("DELETE", path, "", http.StatusOK); got["keyRevoked"] != false || got["server"] != s.server.URL {
		t.Errorf("got %v", got)
	}
	for _, method := range []string{"PUT", "DELETE"} {
		if !strings.Contains(s.log.String(), `"an access token could not be revoked" method=`+method) {
			t.Errorf("%s: the log does not say why the key is left:\n%s", method, s.log)
		}
	}
	checkError(t, "afterwards", b.send("DELETE", path, ""), http.StatusNotFound, "not_found")
}

func TestOwnConnectionDisabledByAnAdministrator(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.disable(service.AsCommandLine("test"), c.ID)
	b := s.browser().login()
	path := accountsAPI + c.Address()
	for request, body := range map[string]string{
		"POST /check": "", "POST /enable": "", "POST /miauth": "", "DELETE ": "",
		"PUT /key": object("key", s.server.AddKey("ali")),
	} {
		method, rest, _ := strings.Cut(request, " ")
		checkError(t, request, b.send(method, path+rest, body), http.StatusForbidden, "disabled_by_administrator")
	}
	b.ask("POST", path+"/disable", "", http.StatusOK)
	if got := s.state(c); got != "disabled administrator" {
		t.Errorf("got %q", got)
	}
}

// beginMiAuth returns the session and the callback of the page that the
// browser is sent to.
func (b *browser) beginMiAuth(path, body string) (session, callback string) {
	b.site.t.Helper()
	page, _ := b.ask("POST", path, body, http.StatusOK)["url"].(string)
	u, err := url.Parse(page)
	if err != nil {
		b.site.t.Fatal(err)
	}
	return strings.TrimPrefix(u.Path, "/miauth/"), u.Query().Get("callback")
}

func TestMiAuth(t *testing.T) {
	const complete = "/api/v1/me/miauth/complete"
	s := newConnectedSite(t)
	s.add("eve", authz.Superadmin)
	b := s.browser().login()
	// The configured origin counts, whatever the browser says.
	b.header.Set("Origin", "https://other.example")
	session, callback := b.beginMiAuth("/api/v1/me/miauth", object("server", s.server.URL))
	if callback != "https://mikao.example/settings/connections/miauth" {
		t.Errorf("the callback is %s", callback)
	}
	checkError(t, "too early", b.send("POST", complete, object("session", "x")), http.StatusConflict, "miauth_ended")
	key := s.server.AddKey("ali")
	s.server.Approve(session, key)

	// The page to come back to only shows itself.
	s.server.Calls()
	for _, reader := range []*browser{b, s.browser()} {
		for _, prefix := range []string{"", pagesAPI} {
			w := reader.send("GET", prefix+miAuthReturnPath+"?session="+session, "")
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), session) ||
				w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("got %d %s with %v", w.Code, w.Body, w.Header())
			}
		}
	}
	if calls := s.server.Calls(); len(calls) != 0 || !s.server.Works(key) {
		t.Errorf("a GET made the calls %v", calls)
	}
	if got := s.browser().send("GET", "/settings/account", "").Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("another page has the policy %q", got)
	}

	eve := s.browser().loginAs("eve")
	checkError(t, "another user", eve.send("POST", complete, object("session", session)), http.StatusConflict, "miauth_ended")
	foreign := s.browser().login()
	foreign.header = http.Header{"Sec-Fetch-Site": {"cross-site"}}
	checkError(t, "another site", foreign.send("POST", complete, object("session", session)), http.StatusForbidden, "cross_origin")

	got := b.ask("POST", complete, object("session", session), http.StatusOK)
	if got["account"] != "ali@"+s.server.Host || got["oldKeyRevoked"] != true {
		t.Errorf("got %v", got)
	}
	checkError(t, "again", b.send("POST", complete, object("session", session)), http.StatusConflict, "miauth_ended")

	// Another key for it, and one that turns out to be somebody else's.
	path := accountsAPI + "ali@" + s.server.Host + "/miauth"
	session, _ = b.beginMiAuth(path, "")
	checkError(t, "without approval", b.send("POST", complete, object("session", session)), http.StatusConflict, "not_approved")
	session, _ = b.beginMiAuth(path, "")
	s.server.Approve(session, s.server.AddKey("bob"))
	s.server.Before("i/revoke-token", func() { s.server.SetDown(true) })
	w := b.send("POST", complete, object("session", session))
	checkError(t, "another account", w, http.StatusConflict, "other_account")
	contains(t, w.Body.String(), "may still be valid")

	if log := s.log.String(); strings.Contains(log, session) || strings.Contains(log, key) || !strings.Contains(log, "could not be revoked") {
		t.Errorf("the log is %s", log)
	}
}

func TestOAuth(t *testing.T) {
	const complete = "/api/v1/me/oauth/complete"
	server := mastodontest.NewFake(t)
	guard, err := netguard.New(server.Host)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "mikao.key")
	if _, err := secret.CreateFile(keyFile); err != nil {
		t.Fatal(err)
	}
	s := newSite(t, nil, service.WithMisskey(guard, secret.NewKeyring(keyFile)), service.WithMastodon())
	s.add("eve", authz.Superadmin)
	b := s.browser().login()
	if got := b.ask("POST", "/api/v1/me/connections/server", object("server", server.URL), http.StatusOK); got["keyEnd"] != "revocable" {
		t.Errorf("got %v", got)
	}
	begin := func(path, body string) string {
		t.Helper()
		page, _ := b.ask("POST", path, body, http.StatusOK)["url"].(string)
		back := server.Approve(t, "ali", page)
		// It comes back to the page whose query proxies keep out of their logs.
		if u, err := url.Parse(page); err != nil || u.Query().Get("redirect_uri") != "https://mikao.example"+miAuthReturnPath+"?app="+back.Get("app") {
			t.Errorf("got %s", page)
		}
		w := b.send("GET", miAuthReturnPath+"?"+back.Encode(), "")
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), back.Get("code")) || strings.Contains(w.Body.String(), back.Get("state")) ||
			w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("got %d %s with %v", w.Code, w.Body, w.Header())
		}
		return object("app", back.Get("app"), "state", back.Get("state"), "code", back.Get("code"))
	}
	body := begin("/api/v1/me/miauth", object("server", server.URL))
	if tokens := server.Tokens(); len(tokens) > 0 {
		t.Error("a GET got a token")
	}
	checkError(t, "another user", s.browser().loginAs("eve").send("POST", complete, body), http.StatusConflict, "miauth_ended")
	foreign := s.browser().login()
	foreign.header = http.Header{"Sec-Fetch-Site": {"cross-site"}}
	checkError(t, "another site", foreign.send("POST", complete, body), http.StatusForbidden, "cross_origin")
	checkError(t, "nobody", s.browser().send("POST", complete, body), http.StatusUnauthorized, "not_logged_in")
	got := b.ask("POST", complete, body, http.StatusOK)
	if got["account"] != "ali@"+server.Host || got["software"] != "mastodon" || got["oldKeyRevoked"] != true {
		t.Errorf("got %v", got)
	}
	checkError(t, "again", b.send("POST", complete, body), http.StatusConflict, "miauth_ended")
	path := accountsAPI + "ali@" + server.Host
	checkError(t, "a token", b.send("PUT", path+"/key", object("key", "abcdefghijklmnopqrstuvwxyz")), http.StatusUnprocessableEntity, "invalid")

	body = begin(path+"/miauth", "")
	server.SetAccount("ali", mastodontest.FakeAccount{ID: "2", Username: "ali"})
	checkError(t, "another account", b.send("POST", complete, body), http.StatusConflict, "other_account")
	// Pages of the account say that it cannot be used.
	if w := b.send("GET", "/a/ali@"+server.Host+"/home", ""); w.Code != http.StatusServiceUnavailable {
		t.Errorf("got %d", w.Code)
	}
	server.Fail("/oauth/revoke", 500)
	if got := b.ask("DELETE", path, "", http.StatusOK); got["keyRevoked"] != false {
		t.Errorf("got %v", got)
	}
	log := s.log.String()
	for _, one := range server.Secrets() {
		if strings.Contains(log, one) {
			t.Errorf("the log is %s", log)
		}
	}
	if !strings.Contains(log, "could not be revoked") {
		t.Errorf("the log is %s", log)
	}
}

func TestCallbackWithoutAConfiguredOrigin(t *testing.T) {
	c := &connections{}
	for origin, want := range map[string]string{
		"https://mikao.example":        "https://mikao.example" + miAuthReturnPath,
		"https://mikao.example:8443":   "https://mikao.example:8443" + miAuthReturnPath,
		"http://127.0.0.1:8080":        "http://127.0.0.1:8080" + miAuthReturnPath,
		"http://mikao.localhost:8080":  "http://mikao.localhost:8080" + miAuthReturnPath,
		"http://mikao.example":         "",
		"https://mikao.example/path":   "",
		"https://user@mikao.example":   "",
		"https://mikao.example?x":      "",
		"javascript:alert(1)//mikao.x": "",
		"null":                         "",
		"":                             "",
	} {
		r, err := http.NewRequest(http.MethodPost, "http://evil.example/", nil)
		if err != nil {
			t.Fatal(err)
		}
		// Neither may decide.
		r.Header.Set("X-Forwarded-Host", "evil.example")
		r.Header.Set("X-Forwarded-Proto", "https")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		got, err := c.callback(r)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: got %q, %v", origin, got, err)
		}
	}
}

func TestConnectionsPageInParts(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	second, _ := s.connect(s.alice, s.other, "ali")
	b := s.browser().login()
	data := string(b.view("/settings/connections?after="+c.ID.String(), http.StatusOK).Page.Data)
	if strings.Contains(data, c.ID.String()) || !strings.Contains(data, second.ID.String()) {
		t.Errorf("got %s", data)
	}
	b.view("/settings/connections?after=x", http.StatusNotFound)

	// They are one's own only, for superadmins too.
	s.add("boss", authz.Superadmin)
	if data := string(s.browser().loginAs("boss").view("/settings/connections", http.StatusOK).Page.Data); !strings.Contains(data, `"connections":[]`) {
		t.Errorf("got %s", data)
	}
}

func TestConnectionsOfOthers(t *testing.T) {
	const page = "/admin/connections"
	s := newConnectedSite(t)
	admin, boss := s.add("admin", authz.Admin), s.add("boss", authz.Superadmin)
	c, key := s.connect(s.alice, s.server, "ali")
	hidden, _ := s.connect(boss, s.server, "boss")
	path := "/api/v1" + page + "/" + c.ID.String()

	// Users see nothing, not even whether somebody exists.
	user := s.browser().login()
	for _, query := range []string{"", "?owner=" + admin.ID.String(), "?owner=" + s.alice.ID.String(), "?owner=x"} {
		if view := user.view(page+query, http.StatusNotFound); view.Page.Name != "not-found" {
			t.Errorf("%s: got %+v", query, view)
		}
	}
	// Administrators may do more with their own, on another page.
	if w := s.browser().loginAs("admin").send("GET", page+"?owner="+admin.ID.String(), ""); w.Header().Get("Location") != "/settings/connections" {
		t.Errorf("one's own: got %d %v", w.Code, w.Header())
	}

	b := s.browser().loginAs("admin")
	for _, query := range []string{"", "?owner=" + s.alice.ID.String()} {
		data := string(b.view(page+query, http.StatusOK).Page.Data)
		contains(t, data, `"account":"ali@`, `"owner":"alice"`, `"state":"active"`)
		if strings.Contains(data, "boss") || strings.Contains(data, "ermissions") || strings.Contains(data, key) {
			t.Errorf("%s: got %s", query, data)
		}
	}
	b.view(page+"?owner="+boss.ID.String(), http.StatusNotFound)
	for _, id := range []string{hidden.ID.String(), "x"} {
		for _, request := range []string{"POST /disable", "POST /enable", "DELETE "} {
			method, rest, _ := strings.Cut(request, " ")
			checkError(t, request, b.send(method, "/api/v1"+page+"/"+id+rest, ""), http.StatusNotFound, "not_found")
		}
	}

	// Not by this way, even if it is one's own.
	superadmin := s.browser().loginAs("boss")
	checkError(t, "a user's own", user.send("POST", path+"/disable", ""), http.StatusNotFound, "not_found")
	checkError(t, "a superadmin's own", superadmin.send("POST", "/api/v1"+page+"/"+hidden.ID.String()+"/disable", ""), http.StatusNotFound, "not_found")

	if w := b.send("POST", path+"/disable", ""); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if got := s.state(c); got != "disabled administrator" {
		t.Errorf("got %q", got)
	}
	checkError(t, "the owner enables it", user.send("POST", accountsAPI+c.Address()+"/enable", ""), http.StatusForbidden, "disabled_by_administrator")
	if w := b.send("POST", path+"/enable", ""); w.Code != http.StatusNoContent {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	s.disable(service.AsUser(s.alice.ID), c.ID)
	checkError(t, "undoing what the owner did", b.send("POST", path+"/enable", ""), http.StatusForbidden, "not_allowed")

	if got := b.ask("DELETE", path, "", http.StatusOK); len(got) != 3 || got["keyRevoked"] != true || got["account"] != c.Address() || s.server.Works(key) {
		t.Errorf("got %v", got)
	}
	if got := s.state(c); got != "not found" {
		t.Errorf("got %q", got)
	}

	// For one's own there are other pages.
	contains(t, string(superadmin.view(page, http.StatusOK).Page.Data), `"own":true`)
}

// The browser asks this before it shows again what it has kept of a page.
func TestAccountCheck(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	w := s.browser().login().send("GET", accountsAPI+c.Address(), "")
	if got := answer(t, "own", w.Code, w.Body.Bytes(), http.StatusOK); got["id"] != c.ID.String() || got["state"] != "active" {
		t.Errorf("got %v", got)
	}
	if calls := s.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
	checkError(t, "a stranger", s.browser().send("GET", accountsAPI+c.Address(), ""), http.StatusUnauthorized, "not_logged_in")
}

func TestCheckServer(t *testing.T) {
	s := newConnectedSite(t)
	const path = "/api/v1/me/connections/server"
	body := object("server", s.server.URL)
	checkError(t, "logged out", s.browser().send("POST", path, body), http.StatusUnauthorized, "not_logged_in")
	b := s.browser().login()
	for stay, want := range map[bool]string{false: "revocable", true: "stays"} {
		s.server.SetKeysStay(stay)
		if got := b.ask("POST", path, body, http.StatusOK); got["keyEnd"] != want {
			t.Errorf("got %v, want %s", got, want)
		}
	}
	s.server.SetLacking("emojis")
	checkError(t, "without what is needed", b.send("POST", path, body), http.StatusUnprocessableEntity, "server_lacks")
}
