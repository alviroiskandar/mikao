package web

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	apitypes "mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

func submissionBody(c service.Connection, key, post string) string {
	return fmt.Sprintf(`{"key":%q,"connection":%q,"post":%s}`, key, c.ID, post)
}

const helloPost = `{"text":"hello","visibility":"home"}`

func TestPostByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	other, _ := s.connect(s.alice, s.other, "ali")
	b := s.browser().login()
	path := accountsAPI + c.Address() + "/notes"
	key := service.NewSubmissionKey()
	var ids []string
	for range 2 { // The second is the same request again.
		w := b.send("POST", path, submissionBody(c, key, helloPost))
		got := readAs[apitypes.Posted](t, w.Body.Bytes())
		if w.Code != http.StatusCreated || got.Account != c.Address() || got.Note == nil || got.Note.Text != "hello" || got.Note.Visibility != "home" {
			t.Errorf("got %d %s", w.Code, w.Body)
		}
		ids = append(ids, got.ID)
	}
	if posts := s.server.Posts(); len(posts) != 1 || ids[0] != ids[1] || posts[0].ID != ids[0] || len(s.other.Posts()) != 0 {
		t.Errorf("got %+v and the ids %v", posts, ids)
	}
	checkError(t, "another text", b.send("POST", path, submissionBody(c, key, `{"text":"bye","visibility":"home"}`)), http.StatusConflict, "key_used")

	// The page shows another connection than the URL leads to.
	checkError(t, "other connection", b.send("POST", path, submissionBody(other, service.NewSubmissionKey(), helloPost)), http.StatusConflict, "other_connection")
	checkError(t, "no connection", b.send("POST", path, `{"key":"`+service.NewSubmissionKey()+`","post":`+helloPost+`}`), http.StatusConflict, "other_connection")
	checkError(t, "no key", b.send("POST", path, submissionBody(c, "", helloPost)), http.StatusUnprocessableEntity, "invalid")

	b.header.Set("Sec-Fetch-Site", "cross-site")
	checkError(t, "another site", b.send("POST", path, submissionBody(c, service.NewSubmissionKey(), helloPost)), http.StatusForbidden, "cross_origin")
	b.header.Set("Sec-Fetch-Site", "same-origin")

	s.server.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusInternalServerError, After: true})
	key = service.NewSubmissionKey()
	for range 2 {
		checkError(t, "unknown", b.send("POST", path, submissionBody(c, key, helloPost)), http.StatusServiceUnavailable, "outcome_unknown")
	}
	if n := len(s.server.Posts()); n != 2 {
		t.Errorf("%d notes were posted, want 2", n)
	}
	if text := s.log.String(); strings.Contains(text, "hello") || strings.Contains(text, "level=ERROR") {
		t.Errorf("logged\n%s", text)
	}
}

func TestNoteActionsByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	poll := map[string]any{"multiple": false, "choices": []map[string]any{{"text": "a", "votes": 0}, {"text": "b", "votes": 0}}}
	id := s.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x", More: map[string]any{"poll": poll}})[0]
	s.server.SetEmojis(map[string]string{"cat": "https://media.example/cat.png"})
	b := s.browser().login()
	at := accountsAPI + c.Address()

	w := b.send("PUT", at+"/notes/"+id+"/reaction", `{"reaction":":cat:"}`)
	if got := readAs[apitypes.ChangedNote](t, w.Body.Bytes()); w.Code != http.StatusOK || got.Note.Reactions[0].Reaction != ":cat@.:" || !got.Note.Reactions[0].Mine {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	w = b.send("DELETE", at+"/notes/"+id+"/reaction", "")
	if got := readAs[apitypes.ChangedNote](t, w.Body.Bytes()); w.Code != http.StatusOK || len(got.Note.Reactions) != 0 {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	w = b.send("POST", at+"/notes/"+id+"/votes", `{"choice":1}`)
	if got := readAs[apitypes.ChangedNote](t, w.Body.Bytes()); w.Code != http.StatusOK || !got.Note.Poll.Choices[1].Mine {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "second vote", b.send("POST", at+"/notes/"+id+"/votes", `{"choice":0}`), http.StatusConflict, "already_voted")
	checkError(t, "no choice", b.send("POST", at+"/notes/"+id+"/votes", `{}`), http.StatusUnprocessableEntity, "invalid")

	w = b.send("POST", at+"/notes/"+id+"/renotes", submissionBody(c, service.NewSubmissionKey(), "null"))
	renote := readAs[apitypes.Posted](t, w.Body.Bytes())
	if w.Code != http.StatusCreated || renote.Note.Renote.ID != id {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "not one's own", b.send("DELETE", at+"/notes/"+id, ""), http.StatusForbidden, "not_own_note")
	if w = b.send("DELETE", at+"/renotes/"+renote.ID, ""); w.Code != http.StatusNoContent {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "gone", b.send("DELETE", at+"/renotes/"+renote.ID, ""), http.StatusNotFound, "not_found_on_server")

	w = b.send("GET", at+"/composer?reply="+id, "")
	if got := readAs[apitypes.Composer](t, w.Body.Bytes()); got.Target == nil || got.Target.Note.ID != id || got.Target.Recipients[0].Username != "uma" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	w = b.send("GET", at+"/recipients?name=%40uma", "")
	if got := readAs[apitypes.MisskeyUser](t, w.Body.Bytes()); got.ID != "iduma" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	w = b.send("GET", at+"/emojis", "")
	if got := readAs[apitypes.EmojiList](t, w.Body.Bytes()); len(got.Items) != 1 || got.Items[0].Name != "cat" {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	s.server.Fail("notes/delete", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 1})
	mine := s.server.AddNotes(misskeytest.FakeNote{By: "ali", Text: "x"})[0]
	if w = b.send("DELETE", at+"/notes/"+mine, ""); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "a few seconds") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestUploadByTheAPI(t *testing.T) {
	s := newConnectedSite(t)
	s.server.SetLimits(3000, 100)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	b.header.Set("Content-Type", uploadType)
	b.header.Set("Content-Disposition", "attachment; filename*=UTF-8''%E5%86%99%22%0a.png")
	path := accountsAPI + c.Address() + "/files"
	w := b.send("POST", path, "abc")
	file := readAs[apitypes.NoteFile](t, w.Body.Bytes())
	if got := s.server.Files(); w.Code != http.StatusCreated || file.Size != 3 || len(got) != 1 || got[0].Name != "写\"_.png" || got[0].By != "ali" {
		t.Errorf("got %d %s, %+v", w.Code, w.Body, got)
	}
	checkError(t, "too large", b.send("POST", path, strings.Repeat("a", 101)), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "empty", b.send("POST", path, ""), http.StatusUnprocessableEntity, "invalid")
	b.header.Set("Sec-Fetch-Site", "cross-site")
	checkError(t, "another site", b.send("POST", path, "abc"), http.StatusForbidden, "cross_origin")
	b.header.Set("Sec-Fetch-Site", "same-origin")
	b.header.Set("Content-Type", "multipart/form-data; boundary=x")
	checkError(t, "a form", b.send("POST", path, "abc"), http.StatusUnsupportedMediaType, "media_type")
	b.header.Set("Content-Type", "application/json")
	w = b.send("PUT", path+"/"+file.ID, `{"description":"A sun","sensitive":true}`)
	if got := readAs[apitypes.NoteFile](t, w.Body.Bytes()); w.Code != http.StatusOK || got.Description != "A sun" || !got.Sensitive {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

// rawUpload sends the head of an upload over a real connection.
func rawUpload(t *testing.T, s *connectedSite, server *httptest.Server, c service.Connection, length string) net.Conn {
	t.Helper()
	b := s.browser().login()
	conn, err := net.Dial("tcp", server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	cookies := []string{}
	for name, value := range b.cookies {
		cookies = append(cookies, name+"="+value)
	}
	_, err = fmt.Fprintf(conn, "POST %s%s/files HTTP/1.1\r\nHost: %s\r\nSec-Fetch-Site: same-origin\r\nContent-Type: %s\r\nCookie: %s\r\n%s\r\n\r\n",
		accountsAPI, c.Address(), server.Listener.Addr(), uploadType, strings.Join(cookies, "; "), length)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func readAnswer(t *testing.T, conn net.Conn) (status int, code string) {
	t.Helper()
	answer, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = answer.Body.Close() }()
	var body errorAnswer
	data, _ := io.ReadAll(answer.Body)
	_ = json.Unmarshal(data, &body)
	return answer.StatusCode, body.Error.Code
}

// The file reaches Misskey while the browser still sends it, and a browser
// that stops ends the upload without leaving anything.
func TestUploadsOverAConnection(t *testing.T) {
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	server := httptest.NewServer(s.Handler)
	t.Cleanup(server.Close) // After the connections, for whose end it waits.

	conn := rawUpload(t, s, server, c, "Transfer-Encoding: chunked")
	_, _ = io.WriteString(conn, "3\r\nabc\r\n0\r\n\r\n")
	if status, code := readAnswer(t, conn); status != http.StatusLengthRequired || code != "length_required" {
		t.Errorf("without a length: got %d %s", status, code)
	}

	conn = rawUpload(t, s, server, c, "Content-Length: 6")
	_, _ = io.WriteString(conn, "abc")
	_ = conn.(*net.TCPConn).CloseWrite()
	if status, code := readAnswer(t, conn); status != http.StatusBadRequest || code != "upload_broken" {
		t.Errorf("cut short: got %d %s", status, code)
	}
	if n := len(s.server.Files()); n != 0 {
		t.Errorf("%d files were stored", n)
	}

	conn = rawUpload(t, s, server, c, "Content-Length: 6")
	for _, part := range []string{"abc", "def"} {
		_, _ = io.WriteString(conn, part)
		time.Sleep(20 * time.Millisecond)
	}
	if status, _ := readAnswer(t, conn); status != http.StatusCreated {
		t.Errorf("got %d", status)
	}

	// Refused before anything was read: the browser gets to see why.
	s.server.SetLimits(0, 1)
	s.server.Calls()
	d, _ := s.connect(s.alice, s.other, "ali")
	s.other.Fail("drive/files/create", misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "NO_FREE_SPACE"})
	const size = 4 << 20
	conn = rawUpload(t, s, server, d, fmt.Sprint("Content-Length: ", size))
	if _, err := conn.Write(make([]byte, size)); err != nil {
		t.Errorf("sending what is refused: %v", err)
	}
	if status, code := readAnswer(t, conn); status != http.StatusConflict || code != "drive_full" {
		t.Errorf("refused: got %d %s", status, code)
	}
}

type fakeControl struct {
	http.ResponseWriter
	deadlines []time.Time
}

func (c *fakeControl) SetReadDeadline(t time.Time) error {
	c.deadlines = append(c.deadlines, t)
	return nil
}

// Each part gets time of its own, and what follows the file gets no limit.
func TestUploadDeadlines(t *testing.T) {
	control := &fakeControl{}
	b := &uploadBody{body: strings.NewReader("abc"), control: http.NewResponseController(control), pause: time.Hour}
	if _, err := io.ReadAll(b); err != nil {
		t.Fatal(err)
	}
	n := len(control.deadlines)
	if n < 2 || !control.deadlines[n-1].IsZero() || slices.ContainsFunc(control.deadlines[:n-1], time.Time.IsZero) {
		t.Errorf("got %v", control.deadlines)
	}
}

func TestComposePage(t *testing.T) {
	s := newConnectedSite(t)
	s.server.SetLimits(3000, 100)
	c, _ := s.connect(s.alice, s.server, "ali")
	ids := s.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "x", More: map[string]any{"visibility": "home"}},
		misskeytest.FakeNote{By: "uma", Text: "x", OnlyFor: "bo"},
	)
	b := s.browser().login()
	path := "/a/" + c.Address() + "/compose"
	view := b.view(path, http.StatusOK)
	got := readAs[pagedata.Compose](t, view.Page.Data).Composer
	if view.Page.Name != "compose" || view.Account.Address != c.Address() || got.TextLimit != 3000 || got.Target != nil {
		t.Errorf("got %+v", view)
	}
	got = readAs[pagedata.Compose](t, b.view(path+"?quote="+ids[0], http.StatusOK).Page.Data).Composer
	if got.Target == nil || !got.Target.Quote || got.Target.Visibilities[0] != "home" {
		t.Errorf("got %+v", got)
	}
	if view = b.view(path+"?reply="+ids[1], http.StatusForbidden); view.Page.Name != "server-problem" {
		t.Errorf("a hidden note: got %+v", view)
	}
	if view = b.view(path+"?reply=n9", http.StatusNotFound); view.Page.Name != "server-problem" {
		t.Errorf("a missing note: got %+v", view)
	}
}
