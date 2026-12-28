package web

import (
	"net/http"
	"strings"
	"testing"

	apitypes "mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/web/pagedata"
)

func follow(username string) misskeytest.FakeNotification {
	return misskeytest.FakeNotification{For: username, Type: "follow", By: "uma"}
}

// Only the operation for it marks notifications as read, whoever loads the
// page and however often: a tab in the background, a browser that loads it
// in advance, or one that goes back.
func TestLoadingNotificationsMarksNothing(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	ids := s.server.Notify(follow("ali"), follow("ali"))
	b := s.browser().login()
	page, operation := "/a/"+c.Address()+"/notifications", accountsAPI+c.Address()+"/notifications"
	for _, path := range []string{page, pagesAPI + page, page + "?until=" + ids[1], operation, operation + "?until=" + ids[1]} {
		for _, method := range []string{"GET", "HEAD"} {
			if w := b.send(method, path, ""); w.Code >= http.StatusMultipleChoices && method == "GET" {
				t.Errorf("%s: got %d %s", path, w.Code, w.Body)
			}
		}
	}
	data := readAs[pagedata.Notifications](t, b.view(page, http.StatusOK).Page.Data)
	if got := data.Notifications; len(got.Items) != 2 || got.Items[0].ID != ids[1] || *got.Newest != ids[1] || *got.Unread != 2 || !data.First {
		t.Errorf("got %+v", data)
	}
	data = readAs[pagedata.Notifications](t, b.view(page+"?until="+ids[1], http.StatusOK).Page.Data)
	if got := data.Notifications; len(got.Items) != 1 || got.Unread != nil || data.First {
		t.Errorf("got %+v", data)
	}
	if n := s.server.Unread("ali"); n != 2 {
		t.Errorf("%d are unread, want 2", n)
	}
	for _, call := range s.server.Calls() {
		if call == "notifications/mark-all-as-read" {
			t.Error("loading has marked them")
		}
	}
}

func TestMarkingNotificationsRead(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	other, _ := s.connect(s.alice, s.other, "ali")
	ids := s.server.Notify(follow("ali"), follow("ali"))
	s.other.Notify(follow("ali"))
	b := s.browser().login()
	path := accountsAPI + c.Address() + "/notifications/read"
	mark := func(seen string) apitypes.ReadMark {
		t.Helper()
		w := b.send("POST", path, `{"seen":"`+seen+`"}`)
		if w.Code != http.StatusOK {
			t.Errorf("got %d %s", w.Code, w.Body)
		}
		return readAs[apitypes.ReadMark](t, w.Body.Bytes())
	}
	if got := mark(ids[0]); got.Marked || len(got.Newer.Items) != 1 || got.Newer.Items[0].ID != ids[1] || s.server.Unread("ali") != 2 {
		t.Errorf("with a newer one: got %+v", got)
	}
	unread := func(want ...int) {
		t.Helper()
		w := b.send("GET", "/api/v1/me/unread-notifications", "")
		got := readAs[apitypes.UnreadCounts](t, w.Body.Bytes()).Accounts
		if len(got) != 2 || got[0].ID != c.ID.String() || got[1].Account != other.Address() ||
			*got[0].Unread != want[0] || *got[1].Unread != want[1] {
			t.Errorf("got %s, want %v", w.Body, want)
		}
	}
	unread(2, 1)
	if got := mark(ids[1]); !got.Marked || got.Newer.Items == nil || s.server.Unread("ali") != 0 {
		t.Errorf("got %+v", got)
	}
	unread(0, 1)

	checkError(t, "nothing said", b.send("POST", path, "{}"), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no id", b.send("POST", path, `{"seen":"a b"}`), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "a stranger", s.browser().send("GET", "/api/v1/me/unread-notifications", ""), http.StatusUnauthorized, "not_logged_in")
	if w := b.send("GET", path, ""); w.Code == http.StatusOK {
		t.Errorf("GET marks them: got %d", w.Code)
	}
}

// Pages do not ask for the numbers of unread notifications, as that would
// take a call for each account.
func TestPagesDoNotCountUnread(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	s.connect(s.alice, s.other, "bo")
	b := s.browser().login()
	b.view("/", http.StatusOK)
	b.view("/a/"+c.Address()+"/home", http.StatusOK)
	b.view("/a/"+c.Address()+"/notifications", http.StatusOK)
	if calls := s.other.Calls(); len(calls) != 0 {
		t.Errorf("the server of another account was asked %v", calls)
	}
	if calls := strings.Join(s.server.Calls(), " "); strings.Count(calls, "i/notifications") != 2 || strings.Count(calls, "timeline") != 1 {
		t.Errorf("the server was asked %s", calls)
	}
}
