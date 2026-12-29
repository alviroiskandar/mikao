package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

const (
	crosspostsPath = "/api/v1/me/crossposts"
	setsPath       = "/api/v1/me/account-sets"
)

func crossBody(post string, keys []string, accounts ...service.Connection) string {
	var targets []string
	for i, c := range accounts {
		targets = append(targets, fmt.Sprintf(`{"connection":%q,"key":%q,"text":null,"files":[]}`, c.ID, keys[i]))
	}
	return fmt.Sprintf(`"post":%s,"targets":[%s]`, post, strings.Join(targets, ","))
}

func newKeys(n int) (keys []string) {
	for range n {
		keys = append(keys, service.NewSubmissionKey())
	}
	return keys
}

func TestCrossPostByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	ali, _ := s.connect(s.alice, s.server, "ali")
	cat, _ := s.connect(s.alice, s.other, "cat")
	b := s.browser().login()
	keys := newKeys(2)
	// It has no account in the URL, so the page's connection need not be told.
	send := func(path, body string) apitypes.CrossPostResults {
		t.Helper()
		w := b.send("POST", crosspostsPath+path, "{"+body+"}")
		if w.Code != http.StatusOK {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
		return readAs[apitypes.CrossPostResults](t, w.Body.Bytes())
	}
	body := crossBody(helloPost, keys, ali, cat)
	if got := send("/check", body+`,"at":null`).Results; len(got) != 2 || got[0].Outcome != service.CrossNotSent || got[0].Problem != nil {
		t.Errorf("got %+v", got)
	}
	s.other.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusBadGateway, After: true})
	for range 2 {
		got := send("", body).Results
		if got[0].Outcome != service.CrossPosted || got[0].NoteID == "" || got[0].Connection != ali.ID.String() ||
			got[1].Outcome != service.CrossUnknown || got[1].Problem.Code != "outcome_unknown" {
			t.Errorf("got %+v", got)
		}
	}
	if got := send("/outcomes", body).Results; got[0].Outcome != service.CrossPosted || got[1].Outcome != service.CrossUnknown {
		t.Errorf("got %+v", got)
	}
	if a, c := len(s.server.Posts()), len(s.other.Posts()); a != 1 || c != 1 {
		t.Errorf("%d and %d notes, want one each", a, c)
	}
	checkError(t, "no accounts", b.send("POST", crosspostsPath, `{"post":`+helloPost+`}`), http.StatusUnprocessableEntity, "invalid")
	b.header.Set("Sec-Fetch-Site", "cross-site")
	checkError(t, "another site", b.send("POST", crosspostsPath, "{"+body+"}"), http.StatusForbidden, "cross_origin")
}

// Somebody else has logged in since the page was loaded. All operations refuse
// the whole, with a code after which the page keeps the draft.
func TestCrossPostOfAnotherReader(t *testing.T) {
	s := newConnectedSite(t)
	ali, _ := s.connect(s.alice, s.server, "ali")
	eve := s.add("eve", authz.User)
	// The same account, connected by both.
	same, _ := s.connect(eve, s.server, "ali")
	theirs, _ := s.connect(eve, s.other, "eve")
	b := s.browser().loginAs("eve")
	at := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	body := crossBody(helloPost, newKeys(2), theirs, ali)
	ids := fmt.Sprintf("[%q,%q]", theirs.ID, ali.ID)
	posts := fmt.Sprintf(`{"posts":[{"connection":%q,"id":%q,"version":1}],"at":%q,"post":%s}`, ali.ID, ali.ID, at, helloPost)
	for _, request := range []struct{ method, path, body string }{
		{"POST", crosspostsPath, "{" + body + "}"},
		{"POST", crosspostsPath + "/check", "{" + body + "}"},
		{"POST", crosspostsPath + "/outcomes", "{" + body + "}"},
		{"POST", crosspostsPath + "/scheduled", "{" + body + `,"at":"` + at + `"}`},
		{"PUT", crosspostsPath + "/scheduled", posts},
		{"POST", crosspostsPath + "/scheduled/cancel", posts},
		{"POST", setsPath, `{"name":"x","connections":` + ids + `}`},
	} {
		w := b.send(request.method, request.path, request.body)
		checkError(t, request.method+" "+request.path, w, http.StatusConflict, "other_connection")
	}
	if n := len(s.server.Posts()) + len(s.other.Posts()); n != 0 {
		t.Errorf("%d notes were posted", n)
	}
	w := b.send("POST", crosspostsPath, "{"+crossBody(helloPost, newKeys(2), theirs, same)+"}")
	if w.Code != http.StatusOK || len(s.server.Posts()) != 1 {
		t.Errorf("with one's own: got %d %s", w.Code, w.Body)
	}
}

func TestCrossScheduledByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	ali, _ := s.connect(s.alice, s.server, "ali")
	cat, _ := s.connect(s.alice, s.other, "cat")
	b := s.browser().login()
	at := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	w := b.send("POST", crosspostsPath+"/scheduled", "{"+crossBody(helloPost, newKeys(2), ali, cat)+`,"at":"`+at+`"}`)
	made := readAs[apitypes.CrossPostResults](t, w.Body.Bytes()).Results
	if w.Code != http.StatusOK || len(made) != 2 || made[1].Scheduled == nil {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	named := func(version int) string {
		var posts []string
		for _, r := range made {
			posts = append(posts, fmt.Sprintf(`{"connection":%q,"id":%q,"version":%d,"text":null}`, r.Connection, r.Scheduled.ID, version))
		}
		return `"posts":[` + strings.Join(posts, ",") + "]"
	}
	change := func(version int) string {
		return "{" + named(version) + `,"at":"` + at + `","post":{"text":"new","visibility":"home"}}`
	}
	checkError(t, "no version", b.send("PUT", crosspostsPath+"/scheduled", change(0)), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no version", b.send("POST", crosspostsPath+"/scheduled/cancel", "{"+named(0)+"}"), http.StatusUnprocessableEntity, "invalid")
	w = b.send("PUT", crosspostsPath+"/scheduled", change(1))
	if got := readAs[apitypes.CrossPostResults](t, w.Body.Bytes()).Results; got[1].Scheduled == nil || got[1].Scheduled.Post.Text != "new" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	w = b.send("PUT", crosspostsPath+"/scheduled", change(1))
	if got := readAs[apitypes.CrossPostResults](t, w.Body.Bytes()).Results; got[1].Outcome != service.CrossRefused || got[1].Problem.Code != "scheduled_changed" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	w = b.send("POST", crosspostsPath+"/scheduled/cancel", "{"+named(2)+"}")
	if got := readAs[apitypes.CrossPostResults](t, w.Body.Bytes()).Results; got[0].Scheduled == nil || got[0].Scheduled.State != service.ScheduledCancelled {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestAccountSetsByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	ali, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	body := func(name string) string { return fmt.Sprintf(`{"name":%q,"connections":[%q]}`, name, ali.ID) }
	w := b.send("POST", setsPath, body("News"))
	made := readAs[apitypes.AccountSet](t, w.Body.Bytes())
	if w.Code != http.StatusCreated || made.Name != "News" || len(made.Accounts) != 1 || made.Accounts[0].Account != ali.Address() {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "the same name", b.send("POST", setsPath, body("news")), http.StatusConflict, "name_taken")
	if w := b.send("PUT", setsPath+"/"+made.ID, body("Other")); w.Code != http.StatusOK {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	if got := readAs[apitypes.AccountSets](t, b.send("GET", setsPath, "").Body.Bytes()); len(got.Items) != 1 || got.Items[0].Name != "Other" {
		t.Errorf("got %+v", got)
	}
	s.add("eve", authz.Superadmin)
	eve := s.browser().loginAs("eve")
	checkError(t, "somebody else's", eve.send("DELETE", setsPath+"/"+made.ID, ""), http.StatusNotFound, "not_found")
	checkError(t, "no id", b.send("DELETE", setsPath+"/x", ""), http.StatusNotFound, "not_found")
	if w := b.send("DELETE", setsPath+"/"+made.ID, ""); w.Code != http.StatusNoContent {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestCopiesByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	ali, _ := s.connect(s.alice, s.server, "ali")
	cat, _ := s.connect(s.alice, s.other, "cat")
	original := s.other.AddNotes(misskeytest.FakeNote{By: "cat", Text: "the original"})[0]
	copied := s.server.AddNotes(misskeytest.FakeNote{By: "cat", Host: "short.example", Text: "a copy",
		More: map[string]any{"uri": s.other.URL + "/notes/" + original}})[0]
	b := s.browser().login()
	copies := func(c, note string) string {
		return crosspostsPath + "/copies?connection=" + c + "&note=" + note
	}
	w := b.send("GET", copies(ali.ID.String(), copied), "")
	got := readAs[apitypes.NoteCopies](t, w.Body.Bytes()).Items
	if len(got) != 1 || got[0].Connection != cat.ID.String() || got[0].ID != original || got[0].Note == nil || got[0].Note.Text != "the original" {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	theirs := s.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "hers"})[0]
	checkError(t, "by somebody else", b.send("GET", copies(ali.ID.String(), theirs), ""), http.StatusForbidden, "not_own_note")
	checkError(t, "no connection", b.send("GET", copies("x", theirs), ""), http.StatusUnprocessableEntity, "invalid")

	s.add("eve", authz.Superadmin)
	eve := s.browser().loginAs("eve")
	body := fmt.Sprintf(`{"notes":[{"connection":%q,"id":%q}]}`, cat.ID, original)
	checkError(t, "of another reader", eve.send("GET", copies(ali.ID.String(), copied), ""), http.StatusConflict, "other_connection")
	checkError(t, "of another reader", eve.send("POST", crosspostsPath+"/deletions", body), http.StatusConflict, "other_connection")

	for _, want := range []service.DeletionOutcome{service.NoteDeleted, service.NoteGone} {
		w = b.send("POST", crosspostsPath+"/deletions", body)
		if got := readAs[apitypes.Deletions](t, w.Body.Bytes()).Results; len(got) != 1 || got[0].Outcome != want || got[0].Problem != nil {
			t.Errorf("got %d %s", w.Code, w.Body)
		}
	}
	w = b.send("POST", crosspostsPath+"/deletions", fmt.Sprintf(`{"notes":[{"connection":%q,"id":%q}]}`, ali.ID, theirs))
	if got := readAs[apitypes.Deletions](t, w.Body.Bytes()).Results; got[0].Outcome != service.NoteStays || got[0].Problem.Code != "not_own_note" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

// What was posted together is found from each of the notes, also if a part of it
// was posted by another request about the same draft.
func TestCopiesOfACrossPostByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	ali, _ := s.connect(s.alice, s.server, "ali")
	cat, _ := s.connect(s.alice, s.other, "cat")
	b := s.browser().login()
	draft, ids := service.NewSubmissionKey(), []string{}
	for _, c := range []service.Connection{ali, cat} {
		w := b.send("POST", crosspostsPath, fmt.Sprintf(`{"draft":%q,%s}`, draft, crossBody(helloPost, newKeys(1), c)))
		if w.Code != http.StatusOK {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
		ids = append(ids, readAs[apitypes.CrossPostResults](t, w.Body.Bytes()).Results[0].NoteID)
	}
	copies := func() []apitypes.NoteCopy {
		t.Helper()
		w := b.send("GET", crosspostsPath+"/copies?connection="+ali.ID.String()+"&note="+ids[0], "")
		return readAs[apitypes.NoteCopies](t, w.Body.Bytes()).Items
	}
	if got := copies(); len(got) != 2 || got[0].ID != ids[0] || got[1].ID != ids[1] || got[1].Connection != cat.ID.String() || got[1].Note == nil || got[1].Problem != nil {
		t.Errorf("got %+v", got)
	}
	s.other.Fail("notes/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	if got := copies(); len(got) != 2 || got[1].Note != nil || got[1].Problem == nil || got[1].Problem.Message == "" {
		t.Errorf("got %+v", got)
	}
}

func TestLimitOfDeletions(t *testing.T) {
	status, detail, known := describe(&service.RefusalError{Reason: service.ErrDeletionLimit, Err: &misskey.Error{Kind: misskey.ErrRateLimited, RetryAfter: 20 * time.Minute}})
	if status != http.StatusTooManyRequests || detail.Code != "rate_limited" || !known || !strings.Contains(detail.Message, "30 deletions in half an hour") || !strings.Contains(detail.Message, "20 minutes") {
		t.Errorf("got %d %+v", status, detail)
	}
}
