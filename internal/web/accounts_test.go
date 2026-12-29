package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/secret"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// connectedSite is a site with two Misskey servers.
type connectedSite struct {
	*site
	server, other *misskeytest.Fake
}

func newConnectedSite(t *testing.T) *connectedSite {
	t.Helper()
	server, other := misskeytest.NewFake(t), misskeytest.NewFake(t)
	keyFile := filepath.Join(t.TempDir(), "mikao.key")
	if _, err := secret.CreateFile(keyFile); err != nil {
		t.Fatal(err)
	}
	site := newSite(t, nil, service.WithMisskey(misskeytest.Guard(t, server, other), secret.NewKeyring(keyFile)))
	return &connectedSite{site, server, other}
}

// connect connects an account to a user, by a new key.
func (s *connectedSite) connect(owner service.User, server *misskeytest.Fake, username string) (service.Connection, string) {
	s.t.Helper()
	key := server.AddKey(username)
	c, err := s.service.Connect(s.t.Context(), service.AsUser(owner.ID), owner.ID, server.URL, config.NewSecret(key))
	if err != nil {
		s.t.Fatal(err)
	}
	server.Calls()
	return c, key
}

func (s *connectedSite) disable(actor service.Actor, id uuid.UUID) {
	s.t.Helper()
	if _, err := s.service.DisableConnection(s.t.Context(), actor, id); err != nil {
		s.t.Fatal(err)
	}
}

// shownView is a view as a browser gets it.
type shownView struct {
	Account  *pagedata.Account
	Accounts []pagedata.Account
	Page     struct {
		Name string
		Data json.RawMessage
	}
}

func (b *browser) view(path string, status int) shownView {
	b.site.t.Helper()
	w := b.send("GET", pagesAPI+path, "")
	var view shownView
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != status {
		b.site.t.Errorf("%s: got %d %s, %v", path, w.Code, w.Body, err)
	}
	return view
}

func TestAccountPage(t *testing.T) {
	s := newConnectedSite(t)
	first, _ := s.connect(s.alice, s.server, "Ali")
	second, _ := s.connect(s.alice, s.other, "ali")
	b := s.browser().login()
	for _, c := range []service.Connection{first, second} {
		view := b.view("/a/"+c.Address()+"/home", http.StatusOK)
		if view.Account == nil || view.Account.ID != c.ID.String() || view.Account.Address != c.Address() ||
			view.Page.Name != "timeline" || len(view.Accounts) != 2 {
			t.Errorf("got %+v", view)
		}
	}
	for _, path := range []string{"/", "/settings/account", "/missing"} {
		view := b.view(path, map[bool]int{true: http.StatusNotFound, false: http.StatusOK}[path == "/missing"])
		if view.Account != nil || len(view.Accounts) != 2 || view.Accounts[0].ID != first.ID.String() {
			t.Errorf("%s: got %+v", path, view)
		}
	}
	if view := s.browser().view("/", http.StatusOK); view.Account != nil || len(view.Accounts) != 0 {
		t.Errorf("a stranger got %+v", view)
	}
}

func TestSpellingsOfAnAccount(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "Ali") // Its host has a port.
	want := "/a/" + c.Address() + "/home"
	b := s.browser().login()
	for path, location := range map[string]string{
		"/a/ali@" + c.Host + "/home":                                  want,
		"/a/ALI%40" + c.Host + "/home?x=1&next=//e%2Fvil":             want + "?x=1&next=//e%2Fvil",
		"/a/" + strings.ReplaceAll(c.Address(), ":", "%3A") + "/home": want,
		"/a/%41li@" + c.Host + "/home":                                want,
	} {
		w := b.send("GET", path, "")
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != location {
			t.Errorf("%s: got %d to %q", path, w.Code, w.Header().Get("Location"))
		}
		w = b.send("GET", pagesAPI+path, "")
		checkError(t, path, w, http.StatusConflict, "load_document")
		var answer errorAnswer
		if json.Unmarshal(w.Body.Bytes(), &answer) != nil || answer.Error.To != location {
			t.Errorf("%s: the view is at %q", path, answer.Error.To)
		}
	}
	if w := b.send("GET", want+"?x=1", ""); w.Code != http.StatusOK {
		t.Errorf("the usual spelling: got %d to %q", w.Code, w.Header().Get("Location"))
	}
	for _, path := range []string{
		"/a/Ali/home", "/a/@" + c.Host + "/home", "/a/Ali@/home", "/a/" + c.Host + "/home", "/a/Ali@%00/home",
		"/a/Ali@" + s.other.Host + "/home", "/a/Ali@" + c.Host + "%2Fhome", "/a/Ali%2540" + c.Host + "/home",
		"/a/x%2F..%2FAli@" + c.Host + "/home", "/a//home", "/a/" + c.ID.String() + "/home",
	} {
		if w := b.send("GET", path, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d to %q", path, w.Code, w.Header().Get("Location"))
		}
	}
}

// Somebody else's account is like one that does not exist, on every route
// that has one, those too that are added later.
func TestAccountsOfOthers(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	var readers []*browser
	for _, role := range authz.Roles {
		s.add("a-"+string(role), role)
		readers = append(readers, s.browser().loginAs("a-"+string(role)))
	}
	routes := 0
	err := chi.Walk(s.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		belongs := strings.Contains(route, "{account}")
		if belongs != (strings.HasPrefix(route, accountPages) || strings.HasPrefix(route, pagesAPI+accountPages) || strings.HasPrefix(route, accountsAPI)) {
			t.Errorf("%s has its account in another place than the others", route)
		}
		if !belongs || method == "HEAD" || method == "OPTIONS" {
			return nil
		}
		routes++
		path := func(address string) string {
			return strings.NewReplacer("{account}", address, "{id}", uuid.New().String(), "{acct}", "uma").Replace(route)
		}
		for i, reader := range readers {
			theirs := reader.send(method, path(c.Address()), "{}")
			// Another spelling must not give it away either.
			respelled := reader.send(method, path("ALI@"+c.Host), "{}")
			none := reader.send(method, path("nobody@"+c.Host), "{}")
			if theirs.Code != http.StatusNotFound || theirs.Body.String() != none.Body.String() || respelled.Code != http.StatusNotFound {
				t.Errorf("%s %s as %s: got %d %s", method, route, authz.Roles[i], theirs.Code, theirs.Body)
			}
		}
		return nil
	})
	if err != nil || routes < 8 {
		t.Errorf("%d routes, %v", routes, err)
	}
}

// Two users of one browser can have connected the same account. A page that the
// first one has left open must not act on what belongs to the second.
func TestPagesOfAnotherConnection(t *testing.T) {
	s := newConnectedSite(t)
	bob := s.add("bob", authz.User)
	mine, _ := s.connect(s.alice, s.server, "ali")
	theirs, _ := s.connect(bob, s.server, "ali")
	b := s.browser().loginAs("bob")
	changes := 0
	err := chi.Walk(s.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, accountsAPI) || method == "HEAD" || method == "OPTIONS" || strings.HasSuffix(route, "/stream") {
			return nil
		}
		path := strings.NewReplacer("{account}", mine.Address(), "{id}", uuid.New().String()).Replace(route)
		asked := len(s.server.Calls())
		b.header.Set(connectionHeader, mine.ID.String())
		checkError(t, method+" "+route, b.send(method, path, "{}"), http.StatusConflict, "other_connection")
		if method != http.MethodGet {
			changes++
			b.header.Set(connectionHeader, "")
			checkError(t, method+" "+route+" without a connection", b.send(method, path, "{}"), http.StatusConflict, "other_connection")
		}
		if calls := s.server.Calls()[asked:]; len(calls) > 0 {
			t.Errorf("%s %s: the server was asked %v", method, route, calls)
		}
		return nil
	})
	if err != nil || changes < 20 {
		t.Errorf("%d changes, %v", changes, err)
	}
	b.header.Set(connectionHeader, theirs.ID.String())
	if w := b.send("POST", accountsAPI+theirs.Address()+"/disable", ""); w.Code != http.StatusOK && w.Code != http.StatusNoContent {
		t.Errorf("their own page: got %d %s", w.Code, w.Body)
	}
}

func TestUnusableAccounts(t *testing.T) {
	s := newConnectedSite(t)
	owner, commandLine := service.AsUser(s.alice.ID), service.AsCommandLine("test")
	b := s.browser().login()
	for name, test := range map[string]struct {
		stop func(id uuid.UUID, key string)
		want string
	}{
		"owner":         {func(id uuid.UUID, _ string) { s.disable(owner, id) }, `"state":"disabled"},"disabledBy":"owner"`},
		"administrator": {func(id uuid.UUID, _ string) { s.disable(commandLine, id) }, `"state":"disabled"},"disabledBy":"administrator"`},
		"invalid": {func(id uuid.UUID, key string) {
			s.server.Revoke(key)
			if _, err := s.service.CheckConnection(t.Context(), owner, id); err != nil {
				t.Fatal(err)
			}
		}, `"state":"invalid"},"disabledBy":null`},
	} {
		c, key := s.connect(s.alice, s.server, name)
		test.stop(c.ID, key)
		view := b.view("/a/"+c.Address()+"/home", http.StatusOK)
		if view.Page.Name != "account-unusable" || !strings.Contains(string(view.Page.Data), test.want) ||
			view.Account == nil || view.Account.ID != c.ID.String() {
			t.Errorf("%s: got %+v, %s", name, view, view.Page.Data)
		}
	}
}

// A loader that is told that the connection cannot be used need not
// care, and one that finds nothing still leaves the account in the header.
func TestAccountLoaderErrors(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	owner := service.AsUser(s.alice.ID)
	auth := &auth{s.service, &addresses{}}
	log := &logged{}
	p := &pages{auth: auth, log: slog.New(slog.NewTextHandler(log, nil))}
	remote := func(kind error) error { return &misskey.Error{Kind: kind, RetryAfter: 90 * time.Second} }
	a := &accounts{s.service, p, &api{auth, slog.New(slog.DiscardHandler)}}
	calls := 0
	r := chi.NewRouter()
	var fail error
	a.page(r, "/x", func(*http.Request, service.Login, service.Connection) (page, error) {
		calls++
		if saysUnusable(fail) {
			s.disable(owner, c.ID)
		}
		return page{}, fail
	})
	b := s.browser().login()
	b.site.Handler = r
	for _, test := range []struct {
		err    error
		status int
		name   string
		says   string
	}{
		{errNotFound, http.StatusNotFound, "not-found", "{}"},
		{errors.New("broken"), http.StatusInternalServerError, "server-error", "{}"},
		{context.DeadlineExceeded, http.StatusInternalServerError, "server-error", "{}"},
		{remote(misskey.ErrUnavailable), http.StatusServiceUnavailable, "server-problem", `"code":"server_unavailable","message":"The server does not answer`},
		{remote(context.DeadlineExceeded), http.StatusServiceUnavailable, "server-problem", `"code":"server_unavailable"`},
		{fmt.Errorf("x: %w", netguard.ErrAddressNotAllowed), http.StatusServiceUnavailable, "server-problem", `"code":"server_not_public"`},
		// As from an answer that has the key.
		{fmt.Errorf("x: %w", misskey.ErrNotMisskey), http.StatusServiceUnavailable, "server-problem", `"code":"not_misskey"`},
		{remote(misskey.ErrNotFound), http.StatusNotFound, "server-problem", `"code":"not_found_on_server"`},
		{remote(misskey.ErrPermissionMissing), http.StatusForbidden, "server-problem", `"code":"permission_missing"`},
		// 409 would make the script load the document.
		{remote(misskey.ErrRefused), http.StatusForbidden, "server-problem", `"code":"server_refused"`},
		{service.ErrTimelineOff, http.StatusForbidden, "server-problem", `"code":"timeline_off"`},
		{remote(misskey.ErrRateLimited), http.StatusTooManyRequests, "server-problem", `so often.","retryAt":"20`},
		{remote(misskey.ErrKeyRefused), http.StatusOK, "account-unusable", ""},
	} {
		fail = test.err
		before := len(log.String())
		view := b.view("/a/"+c.Address()+"/x", test.status)
		if view.Page.Name != test.name || view.Account == nil || !strings.Contains(string(view.Page.Data), test.says) {
			t.Errorf("%v: got %+v, %s", test.err, view, view.Page.Data)
		}
		// mikao's own failures are errors in the log, and others' are not.
		text := log.String()[before:]
		if own := test.name == "server-error"; strings.Contains(text, "level=ERROR") != own {
			t.Errorf("%v: logged %q", test.err, text)
		}
		if test.name == "server-problem" && !errors.Is(test.err, service.ErrTimelineOff) && !strings.Contains(text, "a Misskey server failed") {
			t.Errorf("%v: logged %q", test.err, text)
		}
		if test.status == http.StatusTooManyRequests {
			for _, path := range []string{"", pagesAPI} {
				if got := b.send("GET", path+"/a/"+c.Address()+"/x", "").Header().Get("Retry-After"); got != "90" {
					t.Errorf("%s: Retry-After is %q", path, got)
				}
			}
		}
	}
	b.view("/a/"+c.Address()+"/x", http.StatusOK)
	if calls != 15 {
		t.Errorf("the loader was called %d times, also for a disabled connection", calls)
	}
}

func TestStartPage(t *testing.T) {
	s := newConnectedSite(t)
	b := s.browser().login()
	for _, open := range []string{"true", "false"} {
		if _, err := s.service.ChangeSetting(t.Context(), service.AsCommandLine("test"), "new-connections", open, nil); err != nil {
			t.Fatal(err)
		}
		if view := b.view("/", http.StatusOK); view.Page.Name != "start" || string(view.Page.Data) != `{"open":`+open+`}` {
			t.Errorf("got %s", view.Page.Data)
		}
	}
}
