package web

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	apitypes "mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/web/pagedata"
)

func TestProfilePage(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.AddUsers(misskeytest.FakeUser{Username: "Uma", Host: "remote.example", More: map[string]any{"description": "<b>hello"}})
	id := s.server.AddNotes(
		misskeytest.FakeNote{By: "Uma", Text: "first"},
		misskeytest.FakeNote{By: "vic", Text: "other"},
		misskeytest.FakeNote{By: "Uma", Text: "reply", ReplyID: "n00002"},
	)
	b := s.browser().login()
	base := "/a/" + c.Address() + "/users/"

	s.server.Calls()
	view := b.view(base+"Uma@remote.example", http.StatusOK)
	data := readAs[pagedata.UserProfile](t, view.Page.Data)
	if view.Page.Name != "user-profile" || data.Profile.Acct != "Uma@remote.example" || data.WithReplies || !data.First {
		t.Errorf("got %+v", data)
	}
	wantNotes(t, "notes", data.Notes, id[0])
	if calls := s.server.Calls(); !slices.Equal(calls, []string{"users/show", "users/notes"}) {
		t.Errorf("the server was asked %v", calls)
	}
	data = readAs[pagedata.UserProfile](t, b.view(base+"Uma@remote.example/with-replies", http.StatusOK).Page.Data)
	wantNotes(t, "with replies", data.Notes, id[2], id[0])
	data = readAs[pagedata.UserProfile](t, b.view(base+"Uma@remote.example/with-replies?until="+id[2], http.StatusOK).Page.Data)
	if wantNotes(t, "older", data.Notes, id[0]); data.First || !data.WithReplies {
		t.Errorf("got %+v", data)
	}
	if body := b.send("GET", base+"Uma@remote.example", "").Body.String(); !strings.Contains(body, "hello") || strings.Contains(body, "<b>hello") {
		t.Errorf("got %s", body)
	}

	api := accountsAPI + c.Address() + "/users/idUma/notes"
	wantNotes(t, "by the API", readAs[apitypes.NotePage](t, b.send("GET", api+"?since=n00000", "").Body.Bytes()), id[0])
	wantNotes(t, "by the API", readAs[apitypes.NotePage](t, b.send("GET", api+"/with-replies", "").Body.Bytes()), id[2], id[0])
	checkError(t, "bad id", b.send("GET", accountsAPI+c.Address()+"/users/a.b/notes", ""), http.StatusUnprocessableEntity, "invalid")
}

func TestSpellingsOfAUser(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.AddUsers(
		misskeytest.FakeUser{Username: "Uma"},
		misskeytest.FakeUser{Username: "vic", Host: "remote.example:8443"},
	)
	b := s.browser().login()
	base := "/a/" + c.Address() + "/users/"
	for written, want := range map[string]string{
		"@Uma":                               "Uma",
		"uma":                                "Uma",
		"UMA/followers?after=a":              "Uma/followers?after=a",
		"Uma@" + c.Host:                      "Uma",
		"%40Uma@" + c.Host + "/with-replies": "Uma/with-replies",
		"vic@REMOTE.example:8443/following":  "vic@remote.example:8443/following",
		"vic%40Remote.example%3A8443?x=%2F":  "vic@remote.example:8443?x=%2F",
	} {
		// One spelling can lead to another one, but not in circles.
		location, steps := base+written, 0
		for ; steps < 3; steps++ {
			w := b.send("GET", location, "")
			if w.Code != http.StatusSeeOther {
				break
			}
			location = w.Header().Get("Location")
		}
		if location != base+want || steps == 0 {
			t.Errorf("%s leads to %s after %d steps", written, location, steps)
		}
		checkError(t, written, b.send("GET", pagesAPI+base+written, ""), http.StatusConflict, "load_document")
	}
	// Escapes that are not needed do not make another page, as links have
	// them.
	for _, written := range []string{"Uma", "%55ma", "vic@remote.example:8443", "vic@remote.example%3A8443", "vic%40remote.example:8443/followers"} {
		if w := b.send("GET", base+written, ""); w.Code != http.StatusOK {
			t.Errorf("%s: got %d to %q", written, w.Code, w.Header().Get("Location"))
		}
	}
	s.server.Calls()
	for _, written := range []string{"a@b@c", "@", "..%2Fhome", "%2555ma", "a%20b", "a@", "%00", "a/other"} {
		b.view(base+written, http.StatusNotFound)
	}
	if calls := s.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestUserListPages(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	for i := range pageUsers + 1 {
		s.server.AddFollow("u"+string(rune('a'+i%26))+strings.Repeat("x", i/26), "uma")
	}
	s.server.AddFollow("uma", "ali")
	b := s.browser().login()
	base := "/a/" + c.Address() + "/users/uma"
	s.server.Calls()
	data := readAs[pagedata.UserList](t, b.view(base+"/followers", http.StatusOK).Page.Data)
	if len(data.Users.Items) != pageUsers || data.Users.Next == nil || !data.First || data.Hidden || data.List != "followers" {
		t.Fatalf("got %+v", data)
	}
	if calls := s.server.Calls(); !slices.Equal(calls, []string{"users/show", "users/followers"}) {
		t.Errorf("the server was asked %v", calls)
	}
	query := "/followers?after=" + *data.Users.Next
	data = readAs[pagedata.UserList](t, b.view(base+query, http.StatusOK).Page.Data)
	if len(data.Users.Items) != 1 || data.Users.Next != nil || data.First {
		t.Errorf("got %+v", data)
	}
	more := readAs[apitypes.Page[apitypes.ListedUser]](t, b.send("GET", accountsAPI+c.Address()+"/users/iduma"+query, "").Body.Bytes())
	if len(more.Items) != 1 || more.Items[0].User.Username != "ua" {
		t.Errorf("got %+v", more)
	}
	data = readAs[pagedata.UserList](t, b.view(base+"/following", http.StatusOK).Page.Data)
	if len(data.Users.Items) != 1 || data.Users.Items[0].User.Username != "ali" {
		t.Errorf("got %+v", data)
	}

	s.server.AddUsers(misskeytest.FakeUser{Username: "uma", More: map[string]any{"followersVisibility": "private"}})
	data = readAs[pagedata.UserList](t, b.view(base+"/followers", http.StatusOK).Page.Data)
	if !data.Hidden || data.Users.Items == nil || data.Profile.FollowersCount != nil {
		t.Errorf("hidden: got %+v", data)
	}
	checkError(t, "hidden", b.send("GET", accountsAPI+c.Address()+"/users/iduma/followers", ""), http.StatusForbidden, "list_hidden")
}

func TestFollowOperations(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.AddUsers(
		misskeytest.FakeUser{Username: "shy", Locked: true},
		misskeytest.FakeUser{Username: "foe", More: map[string]any{"isBlocked": true}},
	)
	b := s.browser().login()
	base := accountsAPI + c.Address()
	change := func(method, path string) apitypes.Relation {
		t.Helper()
		w := b.send(method, base+path, "")
		got := readAs[apitypes.FollowChange](t, w.Body.Bytes())
		if w.Code != http.StatusOK || got.Profile == nil {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Body)
		}
		return *got.Profile.Relation
	}
	if got := change("POST", "/users/iduma/follow"); !got.Following {
		t.Errorf("got %+v", got)
	}
	if got := change("DELETE", "/users/iduma/follow"); got.Following {
		t.Errorf("got %+v", got)
	}
	if got := change("POST", "/users/idshy/follow"); got.Following || !got.Requested {
		t.Errorf("got %+v", got)
	}
	if got := change("DELETE", "/users/idshy/follow-request"); got.Requested {
		t.Errorf("got %+v", got)
	}
	checkError(t, "oneself", b.send("POST", base+"/users/idali/follow", ""), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "blocked", b.send("POST", base+"/users/idfoe/follow", ""), http.StatusForbidden, "blocked")

	s.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 1790})
	w := b.send("POST", base+"/users/iduma/follow", "")
	checkError(t, "limit", w, http.StatusTooManyRequests, "rate_limited")
	if !strings.Contains(w.Body.String(), "in 30 minutes") || w.Header().Get("Retry-After") != "1790" {
		t.Errorf("got %s", w.Body)
	}
	s.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	checkError(t, "broken", b.send("POST", base+"/users/iduma/follow", ""), http.StatusServiceUnavailable, "outcome_unknown")
}

func TestFollowRequestsPage(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.AddFollowRequest("bo", "ali")
	s.server.AddFollowRequest("cy", "ali")
	b := s.browser().login()
	page, base := "/a/"+c.Address()+"/follow-requests", accountsAPI+c.Address()+"/follow-requests"
	data := readAs[pagedata.FollowRequests](t, b.view(page, http.StatusOK).Page.Data)
	if len(data.Requests.Items) != 2 || data.Requests.Items[0].User.Username != "cy" || !data.First {
		t.Errorf("got %+v", data)
	}
	own := func() bool {
		return readAs[pagedata.UserProfile](t, b.view("/a/"+c.Address()+"/users/ali", http.StatusOK).Page.Data).Profile.FollowRequests
	}
	if !own() {
		t.Error("one's own profile does not tell of the requests")
	}
	for _, path := range []string{"/idbo/accept", "/idcy/reject"} {
		if w := b.send("POST", base+path, ""); w.Code != http.StatusNoContent {
			t.Errorf("%s: got %d %s", path, w.Code, w.Body)
		}
		checkError(t, path, b.send("POST", base+path, ""), http.StatusNotFound, "no_follow_request")
	}
	if left := readAs[apitypes.Page[apitypes.FollowRequest]](t, b.send("GET", base, "").Body.Bytes()); len(left.Items) != 0 || own() {
		t.Errorf("got %+v", left)
	}
}

func TestProfileThatDoesNotLoad(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.server.AddUsers(misskeytest.FakeUser{Username: "gone", Missing: true},
		misskeytest.FakeUser{Username: "far", Host: "remote.example", Missing: true})
	b := s.browser().login()
	for name, code := range map[string]string{"gone": "not_found_on_server", "far@remote.example": "user_unresolved"} {
		view := b.view("/a/"+c.Address()+"/users/"+name, http.StatusNotFound)
		if view.Page.Name != "server-problem" || readAs[pagedata.ServerProblem](t, view.Page.Data).Code != code {
			t.Errorf("%s: got %s %s", name, view.Page.Name, view.Page.Data)
		}
	}
}
