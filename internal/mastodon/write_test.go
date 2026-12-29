package mastodon

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
)

// keyOf returns the key of a request, whose name net/http writes in its own
// way when it has read it.
func keyOf(r *http.Request) string { return r.Header.Get("Idempotency-Key") }

func TestCreateStatusSaysEverything(t *testing.T) {
	var got map[string]any
	var key string
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		key, got = keyOf(r), nil
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || r.URL.Path != "/api/v1/statuses" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("got %s, %v", r.URL, err)
		}
		_, _ = io.WriteString(w, `{"id":"12"}`)
	})
	want := func(n NewStatus, want string) {
		t.Helper()
		if made, err := client.CreateStatus(t.Context(), n); err != nil || made.ID != "12" {
			t.Fatalf("got %+v, %v", made, err)
		}
		var all map[string]any
		if err := json.Unmarshal([]byte(want), &all); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, all) || key != n.Key {
			t.Errorf("got %v with the key %q, want %v", got, key, all)
		}
	}
	// What is missing here would follow the settings of the account.
	want(NewStatus{Text: "a", Visibility: VisibilityPrivate}, `{"status":"a","spoiler_text":"","visibility":"private","sensitive":false}`)
	want(NewStatus{Text: "a", Visibility: VisibilityDirect, AllowedMentions: []string{}},
		`{"status":"a","spoiler_text":"","visibility":"direct","sensitive":false,"allowed_mentions":[]}`)
	want(NewStatus{
		Key: "k", Text: "a", SpoilerText: "b", Visibility: VisibilityPublic, Sensitive: true, Language: "de", InReplyToID: "1", QuotedStatusID: "2",
		MediaIDs: []string{"3"}, Poll: &NewPoll{[]string{"x", "y"}, true, 300}, AllowedMentions: []string{"4"},
	}, `{"status":"a","spoiler_text":"b","visibility":"public","sensitive":true,"language":"de","in_reply_to_id":"1","quoted_status_id":"2",
		"media_ids":["3"],"poll":{"options":["x","y"],"multiple":true,"expires_in":300},"allowed_mentions":["4"]}`)
}

func TestNothingIsPostedWithoutVisibility(t *testing.T) {
	client, count := fakeServer(t, answers(200, `{"id":"1"}`))
	_, err := client.CreateStatus(t.Context(), NewStatus{Text: "a"})
	checkError(t, err, ErrRefused)
	_, err = client.Reblog(t.Context(), "1", "")
	checkError(t, err, ErrRefused)
	if count.Load() != 0 {
		t.Error("the server was asked")
	}
}

// An id proves that the post was made, whatever else the server says.
func TestAnswerToAPost(t *testing.T) {
	for body, want := range map[string]error{
		`{"id":"12","account":7}`:  nil,
		`{"id":"12"}`:              nil,
		`{"id":12}`:                ErrOutcomeUnknown,
		`{"id":null}`:              ErrOutcomeUnknown,
		`{"error":"x"}`:            ErrOutcomeUnknown,
		`<html>`:                   ErrOutcomeUnknown,
		`{"id":"12","account":{}}`: nil,
	} {
		client, _ := fakeServer(t, answers(200, body))
		made, err := client.CreateStatus(t.Context(), NewStatus{Text: "a", Visibility: VisibilityPublic})
		if !errors.Is(err, want) || err == nil && made.ID != "12" {
			t.Errorf("%s: got %+v, %v", body, made, err)
		}
	}
}

// net/http repeats a request with this header by itself if a connection that
// it has used before breaks, unless it is written as here. The server may have
// made the post by then.
func TestPostIsNotRepeated(t *testing.T) {
	var posts atomic.Int32
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.Method == http.MethodPost {
			if posts.Add(1); keyOf(r) != "k" {
				t.Errorf("got the key %q", keyOf(r))
			}
			panic(http.ErrAbortHandler)
		}
		_, _ = io.WriteString(w, accountJSON)
	})
	for range 3 {
		if err := readCall(client); err != nil { // Leaves a connection to use again.
			t.Fatal(err)
		}
		posts.Store(0)
		_, err := client.CreateStatus(t.Context(), NewStatus{Key: "k", Text: "a", Visibility: VisibilityPublic})
		checkError(t, err, ErrOutcomeUnknown)
		if n := posts.Load(); n != 1 {
			t.Fatalf("the server got the post %d times", n)
		}
	}
}

func TestUnexpectedMentions(t *testing.T) {
	client, _ := fakeServer(t, answers(422, `{"error":"x","unexpected_accounts":[{"acct":"bob"},{"acct":"eve@b.example\n`+secret+`"}]}`))
	_, err := client.CreateStatus(t.Context(), NewStatus{Text: "a", Visibility: VisibilityDirect, AllowedMentions: []string{}})
	e := checked(t, err, ErrRefused)
	if len(e.Unexpected) != 2 || e.Unexpected[0] != "bob" || strings.Contains(e.Unexpected[1], secret) || strings.Contains(e.Unexpected[1], "\n") {
		t.Errorf("got %q", e.Unexpected)
	}
}

func TestCallsThatChangeAPost(t *testing.T) {
	body := `{"id":"5"}`
	client, last := recorder(t, &body)
	ctx := t.Context()
	for path, call := range map[string]func(id string) error{
		"POST /api/v1/statuses/5/reblog":      func(id string) error { _, err := client.Reblog(ctx, id, VisibilityUnlisted); return err },
		"POST /api/v1/statuses/5/unreblog":    func(id string) error { _, err := client.Unreblog(ctx, id); return err },
		"POST /api/v1/statuses/5/favourite":   func(id string) error { _, err := client.Favourite(ctx, id); return err },
		"POST /api/v1/statuses/5/unfavourite": func(id string) error { _, err := client.Unfavourite(ctx, id); return err },
		"DELETE /api/v1/statuses/5":           func(id string) error { return client.DeleteStatus(ctx, id) },
		"GET /api/v1/media/5":                 func(id string) error { _, _, err := client.Media(ctx, id); return err },
		"PUT /api/v1/media/5":                 func(id string) error { _, err := client.DescribeMedia(ctx, id, "a & b"); return err },
	} {
		if err := call("5"); err != nil || last.method+" "+last.path != path || last.authorization != "Bearer "+secret {
			t.Errorf("%s: got %+v, %v", path, last, err)
		}
		switch {
		case strings.HasSuffix(path, "/reblog") && last.form.Get("visibility") != "unlisted",
			last.method == http.MethodDelete && last.query.Get("delete_media") != "true",
			last.method == http.MethodPut && last.form.Get("description") != "a & b":
			t.Errorf("%s: got %+v", path, last)
		}
		*last = sent{}
		checkError(t, call("5/x"), ErrNotFound)
		if last.path != "" {
			t.Errorf("%s: the server was asked for %s", path, last.path)
		}
	}
}

func TestVoteForSeveral(t *testing.T) {
	client, _ := fakeServer(t, func(_ http.ResponseWriter, r *http.Request) {
		if data, _ := io.ReadAll(r.Body); r.URL.Path != "/api/v1/polls/3/votes" || string(data) != `{"choices":[0,2]}` {
			t.Errorf("got %s %s", r.URL, data)
		}
	})
	if err := client.Vote(t.Context(), "3", []int{0, 2}); err != nil {
		t.Error(err)
	}
}

func TestPreferences(t *testing.T) {
	body := `{"posting:default:visibility":"private","posting:default:sensitive":true,"posting:default:language":"id"}`
	client, _ := recorder(t, &body)
	if p, err := client.Preferences(t.Context()); err != nil || p != (Preferences{VisibilityPrivate, true, "id"}) {
		t.Errorf("got %+v, %v", p, err)
	}
	body = `{}`
	_, err := client.Preferences(t.Context())
	checkError(t, err, ErrNotMastodon)
}

func TestAccountsInParts(t *testing.T) {
	client, count := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if n := len(r.URL.Query()["id[]"]); n > 40 {
			t.Errorf("asked for %d", n)
		}
		_, _ = io.WriteString(w, "["+accountJSON+"]")
	})
	ids := slices.Repeat([]string{"1"}, 50)
	if found, err := client.Accounts(t.Context(), ids); err != nil || len(found) != 2 || count.Load() != 2 {
		t.Errorf("got %d in %d calls, %v", len(found), count.Load(), err)
	}
	if found, err := client.Accounts(t.Context(), nil); err != nil || found == nil || len(found) != 0 || count.Load() != 2 {
		t.Errorf("got %v in %d calls, %v", found, count.Load(), err)
	}
}

func TestUploadMedia(t *testing.T) {
	status := http.StatusOK
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := io.ReadAll(file)
		if string(data) != "abc" || header.Filename != "a.png" || r.FormValue("description") != "b" || r.ContentLength <= 0 {
			t.Errorf("got %q, %+v", data, r.Form)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"id":"7","type":"image"}`)
	})
	for code, want := range map[int]bool{http.StatusOK: true, http.StatusAccepted: false} {
		status = code
		m, ready, err := client.UploadMedia(t.Context(), NewMedia{"a.png", "b", 3, strings.NewReader("abc")})
		if err != nil || m.ID != "7" || ready != want {
			t.Errorf("status %d: got %+v, %v, %v", code, m, ready, err)
		}
	}
}

func TestMediaBeingProcessed(t *testing.T) {
	for status, want := range map[int]bool{http.StatusOK: true, http.StatusPartialContent: false} {
		client, _ := fakeServer(t, answers(status, `{"id":"7","type":"video","url":null}`))
		if m, ready, err := client.Media(t.Context(), "7"); err != nil || m.Type != MediaVideo || ready != want {
			t.Errorf("status %d: got %+v, %v, %v", status, m, ready, err)
		}
	}
	client, _ := fakeServer(t, answers(422, `{"error":"x"}`))
	_, _, err := client.Media(t.Context(), "7")
	checkError(t, err, ErrRefused)
}

// A server stores nothing of a file that ends too early.
func TestUploadCutShortIsNoUnknownOutcome(t *testing.T) {
	broken := errors.New("gone")
	client, _ := fakeServer(t, hangUp)
	_, _, err := client.UploadMedia(t.Context(), NewMedia{Name: "a", Size: 9, Content: io.MultiReader(strings.NewReader("a"), iotest.ErrReader(broken))})
	if !errors.Is(err, broken) || errors.Is(err, ErrOutcomeUnknown) {
		t.Errorf("got %v", err)
	}
	_, _, err = client.UploadMedia(t.Context(), NewMedia{Name: "a", Size: 1, Content: strings.NewReader("a")})
	checkError(t, err, ErrOutcomeUnknown)
}

func TestMediaTime(t *testing.T) {
	at := time.UnixMilli(1_798_515_723_059)
	if got, ok := MediaTime("117867526426454612"); !ok || !got.Equal(at) {
		t.Errorf("got %v, %v; want %v", got, ok, at)
	}
	if _, ok := MediaTime("x"); ok {
		t.Error("read a time from no id")
	}
}
