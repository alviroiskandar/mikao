package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	apitypes "mikao/internal/api"
	"mikao/internal/service"
)

func TestScheduledByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	other, _ := s.connect(s.alice, s.other, "ali")
	b := s.browser().login()
	path := accountsAPI + c.Address() + "/scheduled"
	at := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	planned := func(text string) string {
		return fmt.Sprintf(`"at":%q,"post":{"text":%q,"visibility":"home"},"files":[],"recipients":[]`, at.Format(time.RFC3339), text)
	}
	create := func(connection service.Connection, key string) string {
		return fmt.Sprintf(`{"key":%q,"connection":%q,%s}`, key, connection.ID, planned("hello"))
	}
	key := service.NewSubmissionKey()
	var made apitypes.ScheduledPost
	for range 2 { // The second is the same request again.
		w := b.send("POST", path, create(c, key))
		got := readAs[apitypes.ScheduledPost](t, w.Body.Bytes())
		if w.Code != http.StatusCreated || got.State != service.ScheduledPending || !got.At.Equal(at) || got.Post.Text != "hello" ||
			made.ID != "" && got.ID != made.ID {
			t.Errorf("got %d %s", w.Code, w.Body)
		}
		made = got
	}
	checkError(t, "other connection", b.send("POST", path, create(other, service.NewSubmissionKey())), http.StatusConflict, "other_connection")
	checkError(t, "posting it as well", b.send("POST", accountsAPI+c.Address()+"/notes", submissionBody(c, key, helloPost)), http.StatusConflict, "already_scheduled")
	checkError(t, "no time", b.send("POST", path, submissionBody(c, service.NewSubmissionKey(), helloPost)), http.StatusUnprocessableEntity, "invalid")
	// As for posting at once: somebody else's page must not schedule.
	b.header.Set("Sec-Fetch-Site", "cross-site")
	checkError(t, "another site", b.send("POST", path, create(c, service.NewSubmissionKey())), http.StatusForbidden, "cross_origin")
	b.header.Set("Sec-Fetch-Site", "same-origin")

	one := path + "/" + made.ID
	checkError(t, "no version", b.send("PUT", one, "{"+planned("new")+"}"), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no version", b.send("DELETE", one, ""), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no version", b.send("POST", one+"/retry", "{}"), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "no answer", b.send("POST", one+"/resolve", `{"version":1}`), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "outdated", b.send("PUT", one, `{"version":2,`+planned("new")+"}"), http.StatusConflict, "scheduled_changed")
	w := b.send("PUT", one, `{"version":1,`+planned("new")+"}")
	if got := readAs[apitypes.ScheduledPost](t, w.Body.Bytes()); w.Code != http.StatusOK || got.Version != 2 || got.Post.Text != "new" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "through another account", b.send("DELETE", accountsAPI+other.Address()+"/scheduled/"+made.ID+"?version=2", ""), http.StatusNotFound, "not_found")
	checkError(t, "no failure", b.send("POST", one+"/retry", `{"version":2}`), http.StatusConflict, "scheduled_pending")
	checkError(t, "not unknown", b.send("POST", one+"/resolve", `{"version":2,"posted":true}`), http.StatusConflict, "scheduled_pending")
	if w := b.send("DELETE", one+"?version=2", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"post":null`) {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "too late", b.send("PUT", one, `{"version":3,`+planned("new")+"}"), http.StatusConflict, "scheduled_cancelled")
}
