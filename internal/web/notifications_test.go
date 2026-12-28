package web

import (
	"net/http"
	"testing"

	apitypes "mikao/internal/api"
	"mikao/internal/misskeytest"
)

func follow(username string) misskeytest.FakeNotification {
	return misskeytest.FakeNotification{For: username, Type: "follow", By: "uma"}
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
