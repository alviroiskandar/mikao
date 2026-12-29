package web

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/config"
	"mikao/internal/mastodontest"
	"mikao/internal/netguard"
	"mikao/internal/secret"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// newMastodonSite is a site on which alice has connected ali on a Mastodon
// server.
func newMastodonSite(t *testing.T, options ...service.Option) (*site, *mastodontest.Fake, service.Connection) {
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
	s := newSite(t, nil, append(options, service.WithMisskey(guard, secret.NewKeyring(keyFile)))...)
	t.Cleanup(s.service.CloseStreams)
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

// Every route of an account asks the server of its kind, or refuses for a reason
// that belongs to what was asked for, those too that are added later.
func TestRoutesOfAMastodonAccount(t *testing.T) {
	s, server, c := newMastodonSite(t)
	id := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "<p>x</p>"})[0]
	b := s.browser().login()
	manages := []string{"GET ", "DELETE ", "POST /check", "POST /enable", "POST /disable", "PUT /key", "POST /miauth"}
	err := chi.Walk(s.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		_, rest, belongs := strings.Cut(route, "{account}")
		if !belongs || method == "HEAD" || method == "OPTIONS" || slices.Contains(manages, method+" "+rest) || rest == "/stream" || strings.HasSuffix(rest, "/social") {
			return nil
		}
		path := strings.NewReplacer("{account}", c.Address(), "{id}", id, "{acct}", "bob").Replace(route) + "?name=@bob&ids=1"
		w := b.send(method, path, `{"seen":"1","key":"`+strings.Repeat("k", 32)+`","choice":0,"reaction":"\u2764","emoji":"\u2764"}`)
		text := w.Body.String()
		if w.Code >= 500 || strings.Contains(text, "not_supported") {
			t.Errorf("%s %s: got %d %s", method, route, w.Code, text)
		}
		// The id is that of the post, which is none of a user, a file or a
		// scheduled post.
		if w.Code >= 400 && !strings.Contains(route, "{id}") && !slices.Contains([]string{"POST /notes", "POST /files", "POST /scheduled"}, method+" "+rest) {
			t.Errorf("%s %s: got %d %s", method, route, w.Code, text)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	checkError(t, "social", b.send("GET", accountsAPI+c.Address()+"/timelines/social", ""), http.StatusNotFound, "no_timeline")
}

func TestWritingWithAMastodonAccount(t *testing.T) {
	s, server, c := newMastodonSite(t)
	b := s.browser().login()
	at := accountsAPI + c.Address()
	options := func(names ...string) (list []any) {
		for _, name := range names {
			list = append(list, map[string]any{"title": name, "votes_count": 0})
		}
		return list
	}
	poll := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "x", More: map[string]any{
		"poll": map[string]any{"id": "1", "multiple": true, "options": options("a", "b", "c")},
	}})[0]
	w := b.send("POST", at+"/notes/"+poll+"/votes", `{"choices":[0,2]}`)
	if got := readAs[apitypes.ChangedNote](t, w.Body.Bytes()).Note.Poll; !got.Choices[0].Mine || got.Choices[1].Mine || !got.Choices[2].Mine || !got.Closed {
		t.Errorf("got %s", w.Body)
	}
	checkError(t, "both", b.send("POST", at+"/notes/"+poll+"/votes", `{"choice":1,"choices":[0,2]}`), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "none", b.send("POST", at+"/notes/"+poll+"/votes", `{}`), http.StatusUnprocessableEntity, "invalid")

	// Errors have the words of the server.
	w = b.send("DELETE", at+"/notes/"+poll, "")
	checkError(t, "not one's own", w, http.StatusForbidden, "not_own_note")
	if !strings.Contains(w.Body.String(), "This account has not written the post.") {
		t.Errorf("got %s", w.Body)
	}
	view := b.view("/a/"+c.Address()+"/compose?quote="+poll, http.StatusForbidden)
	if !strings.Contains(string(view.Page.Data), "The author does not let this account quote the post.") {
		t.Errorf("got %s", view.Page.Data)
	}

	server.UploadedBefore(20 * time.Hour)
	b.header.Set("Content-Type", "application/octet-stream")
	b.header.Set("Content-Disposition", `attachment; filename="a.png"`)
	w = b.send("POST", at+"/files", "abc")
	b.header.Del("Content-Type")
	b.header.Del("Content-Disposition")
	file := readAs[apitypes.NoteFile](t, w.Body.Bytes())
	if file.Name != "a.png" || file.KeptUntil == nil {
		t.Fatalf("got %s", w.Body)
	}
	w = b.send("POST", at+"/scheduled", fmt.Sprintf(`{"key":%q,"at":%q,"post":{"text":"a","visibility":"home","fileIds":[%q]},"files":[{"id":%q,"name":"a.png"}]}`,
		service.NewSubmissionKey(), time.Now().Add(10*time.Hour).Format(time.RFC3339), file.ID, file.ID))
	checkError(t, "after the server has deleted the file", w, http.StatusUnprocessableEntity, "files_expire")
	if !strings.Contains(w.Body.String(), `"field":"time"`) {
		t.Errorf("got %s", w.Body)
	}
}

func TestAbilitiesInViews(t *testing.T) {
	s, _, c := newMastodonSite(t)
	view := s.browser().login().view("/a/"+c.Address()+"/home", http.StatusOK)
	can := view.Account.Can
	if !can.Write || can.Reactions || !can.NamesRecipients || !can.VotesTogether || !can.SensitiveNotes || can.KeepsFiles || !can.Follow || can.FollowsMoved || !can.Notifications || !can.Live || can.TellsAll || can.ShowsOnline || !can.HomeEnds || can.Words != service.WordsPosts || slices.Contains(can.Timelines, service.TimelineSocial) {
		t.Errorf("got %+v", can)
	}
	if view.Account.Lacks == nil || len(view.Account.Lacks) != 0 {
		t.Errorf("lacks %v", view.Account.Lacks)
	}
	if !view.Accounts[0].Can.Live {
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

func TestStreamOfAMastodonAccount(t *testing.T) {
	s, server, c := newMastodonSite(t, service.WithStreams(slog.New(slog.DiscardHandler), longTimes))
	listening := httptest.NewServer(s)
	defer listening.Close()
	streaming := &streamingSite{&connectedSite{site: s}, listening.URL}
	b := s.browser().login()
	// As long as the server has no stream, nothing is said to be live.
	open := streaming.open(b, c)
	open.ask(service.TimelineHome)
	time.Sleep(100 * time.Millisecond)
	server.SetStreaming(true)
	for {
		m, err := open.read()
		if err != nil {
			t.Fatal(err)
		}
		if m.Type == apitypes.StreamLive && m.Timeline != nil {
			break
		}
	}
	if _, opened, _ := server.Streams(); opened != 1 {
		t.Errorf("%d streams were opened", opened)
	}
	id := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "<p>Hello</p>"})[0]
	server.TellStatus("user", "update", id)
	if m := open.next(apitypes.StreamNote); m.Note.ID != id || m.Note.Text != "Hello" || len(m.Note.Content) != 1 {
		t.Errorf("got %+v", m.Note)
	}
	// A page asks for no timeline that the server has not.
	open.ask(service.TimelineSocial)
	open.wantClose("a timeline that is not there", websocket.StatusNormalClosure)
}
