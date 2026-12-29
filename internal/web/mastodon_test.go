package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"mikao/internal/config"
	"mikao/internal/mastodontest"
	"mikao/internal/netguard"
	"mikao/internal/secret"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// newMastodonSite is a site on which alice has connected ali on a Mastodon
// server.
func newMastodonSite(t *testing.T) (*site, *mastodontest.Fake, service.Connection) {
	t.Helper()
	server := mastodontest.NewFake(t)
	guard, err := netguard.New(server.Host)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "mikao.key")
	if _, err := secret.CreateFile(keyFile); err != nil {
		t.Fatal(err)
	}
	s := newSite(t, nil, service.WithMisskey(guard, secret.NewKeyring(keyFile)))
	owner := service.AsUser(s.alice.ID)
	page, err := s.service.BeginMiAuth(t.Context(), owner, server.URL, "https://mikao.example"+miAuthReturnPath)
	if err != nil {
		t.Fatal(err)
	}
	back := server.Approve(t, "ali", page)
	made, err := s.service.CompleteOAuth(t.Context(), owner, service.OAuthReturn{
		App: back.Get("app"), State: config.NewSecret(back.Get("state")), Code: config.NewSecret(back.Get("code")),
	})
	if err != nil {
		t.Fatal(err)
	}
	server.Calls()
	return s, server, made.Connection
}

// Every route of an account does what mikao can do there, or refuses before the
// server hears of it, those too that are added later.
func TestRoutesOfAMastodonAccount(t *testing.T) {
	s, server, c := newMastodonSite(t)
	id := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "<p>x</p>"})[0]
	b := s.browser().login()
	reads := []string{
		"/home", "/local", "/global", "/notes/{id}", "/users/{acct}", "/users/{acct}/with-replies", "/users/{acct}/followers", "/users/{acct}/following",
		"/timelines/home", "/timelines/local", "/timelines/global", "/notes/{id}/replies",
		"/users/{id}/notes", "/users/{id}/notes/with-replies", "/users/{id}/followers", "/users/{id}/following",
		"/notifications", "/follow-requests",
	}
	changes := []string{
		"/notifications/read", "/users/{id}/follow", "/users/{id}/follow-request", "/follow-requests/{id}/accept", "/follow-requests/{id}/reject",
	}
	manages := []string{"GET ", "DELETE ", "POST /check", "POST /enable", "POST /disable", "PUT /key", "POST /miauth"}
	err := chi.Walk(s.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		_, rest, belongs := strings.Cut(route, "{account}")
		if !belongs || method == "HEAD" || method == "OPTIONS" || slices.Contains(manages, method+" "+rest) || rest == "/stream" {
			return nil
		}
		path := strings.NewReplacer("{account}", c.Address(), "{id}", id, "{acct}", "bob").Replace(route) + "?name=@bob"
		w := b.send(method, path, `{"connection":"`+c.ID.String()+`","seen":"1","key":"`+strings.Repeat("k", 32)+`","choice":0,"reaction":"\u2764"}`)
		calls := server.Calls()
		if slices.Contains(reads, rest) && method == "GET" {
			// The id is that of the post, which is no user.
			if w.Code != http.StatusOK && !strings.Contains(route, "/users/{id}") {
				t.Errorf("%s %s: got %d %s", method, route, w.Code, w.Body)
			}
			return nil
		}
		if slices.Contains(changes, rest) {
			// The id is that of the post, which is no user.
			if len(calls) == 0 || w.Code >= 400 && !strings.Contains(route, "{id}") {
				t.Errorf("%s %s: got %d %s, and the server was asked %v", method, route, w.Code, w.Body, calls)
			}
			return nil
		}
		if len(calls) > 0 || w.Code < 400 || w.Code >= 500 {
			t.Errorf("%s %s: got %d %s, and the server was asked %v", method, route, w.Code, w.Body, calls)
		}
		if text := w.Body.String(); method == "GET" && !strings.Contains(text, "not_supported") && !strings.HasSuffix(route, "/scheduled/{id}") && !strings.HasSuffix(route, "/social") {
			t.Errorf("%s: got %s", route, text)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	checkError(t, "social", b.send("GET", accountsAPI+c.Address()+"/timelines/social", ""), http.StatusNotFound, "no_timeline")
	view := b.view("/a/"+c.Address()+"/compose", http.StatusForbidden)
	if view.Page.Name != "server-problem" || !strings.Contains(string(view.Page.Data), "mikao cannot do this yet with accounts on this server.") {
		t.Errorf("got %s", view.Page.Data)
	}
}

func TestAbilitiesInViews(t *testing.T) {
	s, _, c := newMastodonSite(t)
	view := s.browser().login().view("/a/"+c.Address()+"/home", http.StatusOK)
	can := view.Account.Can
	if can.Write || !can.Follow || can.FollowsMoved || !can.Notifications || can.Live || !can.HomeEnds || can.Words != service.WordsPosts || slices.Contains(can.Timelines, service.TimelineSocial) {
		t.Errorf("got %+v", can)
	}
	if view.Account.Lacks == nil || len(view.Account.Lacks) != 0 {
		t.Errorf("lacks %v", view.Account.Lacks)
	}
	if view.Accounts[0].Can.Live {
		t.Error("the list of accounts says something else")
	}
}

func TestTreeInViews(t *testing.T) {
	s, server, c := newMastodonSite(t)
	server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: `<p onclick="x()">a<script>alert(1)</script></p>`})
	view := s.browser().login().view("/a/"+c.Address()+"/home", http.StatusOK)
	var data pagedata.Timeline
	if err := json.Unmarshal(view.Page.Data, &data); err != nil {
		t.Fatal(err)
	}
	if n := data.Notes.Items[0]; n.Text != "a" || len(n.Content) != 1 || strings.Contains(string(view.Page.Data), "alert") {
		t.Errorf("got %s", view.Page.Data)
	}
}

// A browser must not come back again and again.
func TestStreamOfAnAccountThatHasNone(t *testing.T) {
	s, _, c := newMastodonSite(t)
	listening := httptest.NewServer(s)
	defer listening.Close()
	streaming := &streamingSite{&connectedSite{site: s}, listening.URL}
	streaming.open(s.browser().login(), c).wantClose("a stream", closeUnusable)
}
