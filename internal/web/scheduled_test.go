package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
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

func TestScheduledPages(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	owner := service.AsUser(s.alice.ID)
	target := s.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "a question"})[0]
	made, err := s.service.Schedule(t.Context(), owner, c.ID, service.NewSubmissionKey(), time.Now().Add(time.Hour),
		service.ScheduledContent{Post: service.Post{Text: "an answer", Visibility: "home", ReplyID: target}})
	if err != nil {
		t.Fatal(err)
	}
	b := s.browser().login()
	list := accountPages + c.Address() + "/scheduled"
	page := readAs[pagedata.Scheduled](t, b.view(list, http.StatusOK).Page.Data)
	if len(page.Posts.Waiting) != 1 || page.Posts.Waiting[0].Post.Text != "an answer" {
		t.Errorf("got %+v", page)
	}
	edit := readAs[pagedata.EditScheduled](t, b.view(list+"/"+made.ID.String(), http.StatusOK).Page.Data)
	if edit.Gone || edit.Composer == nil || edit.Composer.Target.Note.ID != target || edit.Post.Version != 1 {
		t.Errorf("got %+v", edit)
	}
	s.server.DeleteNote(target)
	edit = readAs[pagedata.EditScheduled](t, b.view(list+"/"+made.ID.String(), http.StatusOK).Page.Data)
	if !edit.Gone || edit.Composer == nil || edit.Composer.Target != nil {
		t.Errorf("without the other note: got %+v", edit)
	}
	for _, id := range []string{"x", c.ID.String()} {
		if w := b.send("GET", list+"/"+id, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d", id, w.Code)
		}
	}

	// What waits shows also while the account cannot be used.
	s.disable(owner, c.ID)
	if page := readAs[pagedata.Scheduled](t, b.view(list, http.StatusOK).Page.Data); len(page.Posts.Waiting) != 1 {
		t.Errorf("got %+v", page)
	}
	if body := b.send("GET", pagesAPI+list, "").Body.String(); !strings.Contains(body, `"state":"disabled"`) {
		t.Errorf("got %s", body)
	}
	if _, err := s.service.CancelScheduled(t.Context(), owner, c.ID, made.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.service.EnableConnection(t.Context(), owner, c.ID); err != nil {
		t.Fatal(err)
	}
	if edit := readAs[pagedata.EditScheduled](t, b.view(list+"/"+made.ID.String(), http.StatusOK).Page.Data); edit.Composer != nil || edit.Post.State != service.ScheduledCancelled {
		t.Errorf("got %+v", edit)
	}
}

// Administrators see that accounts exist, but not what is planned with them.
func TestAdministratorsDoNotSeeScheduledPosts(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	_, err := s.service.Schedule(t.Context(), service.AsUser(s.alice.ID), c.ID, service.NewSubmissionKey(), time.Now().Add(time.Hour),
		service.ScheduledContent{Post: service.Post{Text: "a private thought", Visibility: "home"}})
	if err != nil {
		t.Fatal(err)
	}
	s.add("root", authz.Superadmin)
	admin := s.browser().loginAs("root")
	for _, path := range []string{
		"/", "/admin/users", "/admin/users/" + s.alice.ID.String(), "/admin/connections", "/admin/audit", accountPages + c.Address() + "/scheduled",
	} {
		if body := admin.send("GET", pagesAPI+path, "").Body.String(); strings.Contains(body, "private") {
			t.Errorf("%s shows the text", path)
		}
	}
}
