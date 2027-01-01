package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	apitypes "mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/web/pagedata"
)

func readAs[T any](t *testing.T, data []byte) (value T) {
	t.Helper()
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("%v in %s", err, data)
	}
	return value
}

func wantNotes(t *testing.T, what string, page apitypes.NotePage, want ...string) {
	t.Helper()
	got := []string{}
	for _, n := range page.Items {
		got = append(got, n.ID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func TestTimelinePages(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	var notes []misskeytest.FakeNote
	for range pageNotes + 1 {
		notes = append(notes, misskeytest.FakeNote{By: "uma", Text: "<b>note</b>"})
	}
	id := s.server.AddNotes(notes...)
	slices.Reverse(id)
	b := s.browser().login()
	for name, endpoint := range map[string]string{
		"home": "notes/timeline", "local": "notes/local-timeline", "social": "notes/hybrid-timeline", "global": "notes/global-timeline",
	} {
		s.server.Calls()
		view := b.view("/a/"+c.Address()+"/"+name, http.StatusOK)
		data := readAs[pagedata.Timeline](t, view.Page.Data)
		if view.Page.Name != "timeline" || string(data.Name) != name || !data.First {
			t.Errorf("got %+v", data)
		}
		wantNotes(t, name, data.Notes, id[:pageNotes]...)
		// One look at a timeline is one call.
		if calls := s.server.Calls(); !slices.Equal(calls, []string{endpoint}) {
			t.Errorf("%s: the server was asked %v", name, calls)
		}

		// The page after it, and the same for the script.
		query := "?until=" + *data.Notes.Next
		older := readAs[pagedata.Timeline](t, b.view("/a/"+c.Address()+"/"+name+query, http.StatusOK).Page.Data)
		wantNotes(t, "older", older.Notes, id[pageNotes])
		if older.First {
			t.Error("an older part calls itself the first")
		}
		w := b.send("GET", accountsAPI+c.Address()+"/timelines/"+name+query, "")
		wantNotes(t, "older by the API", readAs[apitypes.NotePage](t, w.Body.Bytes()), id[pageNotes])
		w = b.send("GET", accountsAPI+c.Address()+"/timelines/"+name+"?since="+id[1], "")
		wantNotes(t, "newer by the API", readAs[apitypes.NotePage](t, w.Body.Bytes()), id[0])
	}
	// The document has them too, escaped.
	if body := b.send("GET", "/a/"+c.Address()+"/home", "").Body.String(); !strings.Contains(body, id[0]) || strings.Contains(body, "<b>note") {
		t.Errorf("got %s", body)
	}
	for _, query := range []string{"?until=a%2Fb", "?since=%22", "?since=a&until=b"} {
		b.view("/a/"+c.Address()+"/home"+query, http.StatusNotFound)
		checkError(t, query, b.send("GET", accountsAPI+c.Address()+"/timelines/home"+query, ""), http.StatusUnprocessableEntity, "invalid")
	}
}

func TestThreadPage(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.AddNotes(
		misskeytest.FakeNote{ID: "n1", By: "uma", Text: "first"},
		misskeytest.FakeNote{ID: "n2", By: "uma", Text: "second", ReplyID: "n1"},
		misskeytest.FakeNote{ID: "n3", By: "uma", Text: "reply", ReplyID: "n2"},
		misskeytest.FakeNote{ID: "n4", By: "uma", Text: "another", ReplyID: "n2"},
		misskeytest.FakeNote{ID: "n5", By: "uma", Text: "hidden", OnlyFor: "bo"},
	)
	b := s.browser().login()
	page := "/a/" + c.Address() + "/notes/"
	data := readAs[pagedata.NoteThread](t, b.view(page+"n2", http.StatusOK).Page.Data)
	if got := data.Thread; got.Note.ID != "n2" || len(got.Ancestors) != 1 || len(got.Replies.Items) != 2 || !data.First {
		t.Errorf("got %+v", data)
	}
	data = readAs[pagedata.NoteThread](t, b.view(page+"n2?after=n3", http.StatusOK).Page.Data)
	if got := data.Thread.Replies.Items; len(got) != 1 || got[0].Note.ID != "n4" || data.First {
		t.Errorf("got %+v", data)
	}
	w := b.send("GET", accountsAPI+c.Address()+"/notes/n2/replies?after=n3", "")
	if got := readAs[apitypes.Replies](t, w.Body.Bytes()); len(got.Items) != 1 || got.Items[0].Note.ID != "n4" {
		t.Errorf("got %s", w.Body)
	}
	if got := readAs[pagedata.NoteThread](t, b.view(page+"n5", http.StatusOK).Page.Data).Thread.Note; !got.Hidden || got.Text != "" {
		t.Errorf("a hidden note: got %+v", got)
	}
	if view := b.view(page+"n9", http.StatusNotFound); view.Page.Name != "server-problem" {
		t.Errorf("a missing note: got %+v", view)
	}
	if view := b.view(page+"n%2F9", http.StatusNotFound); view.Page.Name != "not-found" {
		t.Errorf("no id of a note: got %+v", view)
	}
}

func TestHashtags(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.SetHashtags(misskeytest.FakeHashtag{Tag: "caturday", UsersCount: 12})
	got := readAs[apitypes.Hashtags](t, s.browser().login().send("GET", accountsAPI+c.Address()+"/hashtags", "").Body.Bytes())
	if len(got.Items) != 1 || got.Items[0] != (apitypes.Hashtag{Name: "caturday", Users: 12}) {
		t.Errorf("got %+v", got)
	}
}

func TestHashtagPage(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	id := s.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "#猫"}, misskeytest.FakeNote{By: "uma", Text: "#猫 again"}, misskeytest.FakeNote{By: "uma", Text: "#a/b"},
		misskeytest.FakeNote{By: "uma", Text: "#%2f"},
	)
	b := s.browser().login()
	for written, want := range map[string]struct {
		name  string
		notes []string
	}{
		"%E7%8C%AB": {"猫", []string{id[1], id[0]}}, "%23%E7%8C%AB": {"猫", []string{id[1], id[0]}},
		"a%2Fb": {"a/b", id[2:3]}, "%252f": {"%2f", id[3:]}, "none": {"none", nil},
	} {
		view := b.view("/a/"+c.Address()+"/tags/"+written, http.StatusOK)
		data := readAs[pagedata.HashtagNotes](t, view.Page.Data)
		if view.Page.Name != "hashtag" || data.Hashtag != want.name || !data.First {
			t.Errorf("%s: got %+v", written, view.Page)
		}
		wantNotes(t, written, data.Notes, want.notes...)
		w := b.send("GET", accountsAPI+c.Address()+"/hashtags/"+written+"/notes", "")
		wantNotes(t, written+" by the API", readAs[apitypes.NotePage](t, w.Body.Bytes()), want.notes...)
	}
	older := readAs[pagedata.HashtagNotes](t, b.view("/a/"+c.Address()+"/tags/%E7%8C%AB?until="+id[1], http.StatusOK).Page.Data)
	if wantNotes(t, "older", older.Notes, id[0]); older.First {
		t.Error("an older part calls itself the first")
	}
	b.view("/a/"+c.Address()+"/tags/a%20b", http.StatusNotFound)
	checkError(t, "no name", b.send("GET", accountsAPI+c.Address()+"/hashtags/a%20b/notes", ""), http.StatusUnprocessableEntity, "invalid")
}

func TestTimelineWhileTheServerFails(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	page, operation := "/a/"+c.Address()+"/local", accountsAPI+c.Address()+"/timelines/local"
	for _, test := range []struct {
		failure misskeytest.FakeFailure
		status  int
		code    string
	}{
		{misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "LTL_DISABLED"}, http.StatusForbidden, "timeline_off"},
		{misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 60}, http.StatusTooManyRequests, "rate_limited"},
		{misskeytest.FakeFailure{Status: http.StatusBadGateway}, http.StatusServiceUnavailable, "server_unavailable"},
	} {
		s.server.Fail("notes/local-timeline", test.failure)
		data := readAs[pagedata.ServerProblem](t, b.view(page, test.status).Page.Data)
		if data.Code != test.code || strings.Contains(data.Message, "key") {
			t.Errorf("got %+v", data)
		}
		checkError(t, test.code, b.send("GET", operation, ""), test.status, test.code)
	}
	if text := s.log.String(); strings.Contains(text, "level=ERROR") {
		t.Errorf("logged as mikao's failure:\n%s", text)
	}
}
