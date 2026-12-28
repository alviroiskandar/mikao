package service_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func public(text string) service.Post {
	return service.Post{Text: text, Visibility: misskey.VisibilityPublic}
}

// texts returns what was posted to a server.
func texts(server *misskeytest.Fake) []string {
	texts := []string{}
	for _, post := range server.Posts() {
		texts = append(texts, post.By+": "+post.Text)
	}
	return texts
}

func wantPosts(t *testing.T, what string, server *misskeytest.Fake, want ...string) {
	t.Helper()
	if got := texts(server); !slices.Equal(got, want) {
		t.Errorf("%s: %q was posted, want %q", what, got, want)
	}
}

func TestSameKeyPostsOnce(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	other, _ := f.connect(alice, f.server, "bo")
	key := service.NewSubmissionKey()
	first, err := f.Post(t.Context(), actor, c.ID, key, public("hello"))
	must(t, err)
	if first.ID == "" || first.Note == nil || first.Note.ID != first.ID || *first.Note.Text != "hello" {
		t.Errorf("got %+v", first)
	}
	again, err := f.Post(t.Context(), actor, c.ID, key, public("hello"))
	must(t, err)
	if again.ID != first.ID || again.Note == nil || *again.Note.Text != "hello" {
		t.Errorf("got %+v", again)
	}
	_, err = f.Post(t.Context(), actor, c.ID, key, public("something else"))
	wantError(t, "other content", err, service.ErrKeyUsed)
	_, err = f.Renote(t.Context(), actor, c.ID, key, first.ID, "")
	wantError(t, "a renote", err, service.ErrKeyUsed)
	wantPosts(t, "one key", f.server, "ali: hello")

	// It holds after a restart, and when the note is gone.
	f.restart(f.guard, f.keyFile)
	f.server.DeleteNote(first.ID)
	again, err = f.Post(t.Context(), actor, c.ID, key, public("hello"))
	if err != nil || again.ID != first.ID || again.Note != nil {
		t.Errorf("got %+v, %v", again, err)
	}
	wantPosts(t, "after a restart", f.server, "ali: hello")

	// Keys of other accounts are others, and so is another key.
	_, err = f.Post(t.Context(), actor, other.ID, key, public("hello"))
	must(t, err)
	_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("hello"))
	must(t, err)
	wantPosts(t, "other keys", f.server, "ali: hello", "bo: hello", "ali: hello")

	original := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "original"})[0]
	for range 2 {
		_, err = f.Renote(t.Context(), actor, c.ID, key+"r", original, "")
		must(t, err)
	}
	if n := len(f.server.Posts()); n != 4 {
		t.Errorf("%d notes, want one renote", n-3)
	}
}

// A double click, or a proxy that repeats a request.
func TestSimultaneousRequestsPostOnce(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	key := service.NewSubmissionKey()
	post := func() error {
		_, err := f.Post(t.Context(), service.AsUser(alice.ID), c.ID, key, public("hello"))
		return err
	}
	inside, release := make(chan struct{}), make(chan struct{})
	f.server.Before("notes/create", func() { close(inside); <-release })
	first := make(chan error, 1)
	go func() { first <- post() }()
	<-inside
	var others sync.WaitGroup
	for range 5 {
		others.Go(func() { wantError(t, "while it is sent", post(), service.ErrStillSending) })
	}
	others.Wait()
	close(release)
	must(t, <-first)
	must(t, post())
	wantPosts(t, "at once", f.server, "ali: hello")

	// Without anything that puts them in an order.
	key = service.NewSubmissionKey()
	for range 10 {
		others.Go(func() {
			if err := post(); err != nil && !errors.Is(err, service.ErrStillSending) {
				t.Error(err)
			}
		})
	}
	others.Wait()
	wantPosts(t, "ten at once", f.server, "ali: hello", "ali: hello")
}

func TestUnknownOutcomeIsNotRepeated(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	post := func(key string) error {
		_, err := f.Post(t.Context(), actor, c.ID, key, public("hello"))
		return err
	}
	// Misskey can fail after it has made the note.
	for _, after := range []bool{true, false} {
		before := len(f.server.Posts())
		f.server.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", After: after})
		key := service.NewSubmissionKey()
		wantError(t, "failed", post(key), misskey.ErrOutcomeUnknown)
		f.server.Fail("notes/create", misskeytest.FakeFailure{})
		f.server.Calls()
		wantError(t, "again", post(key), misskey.ErrOutcomeUnknown)
		if calls := f.server.Calls(); len(calls) != 0 {
			t.Errorf("the server was asked %v", calls)
		}
		if n := len(f.server.Posts()) - before; n != map[bool]int{true: 1, false: 0}[after] {
			t.Errorf("%d notes", n)
		}
	}
	f.wantState(c.ID, "active")
}

// If mikao is stopped while it sends, nobody knows what became of the note.
func TestInterruptedPostIsUnknown(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	key := service.NewSubmissionKey()
	post := func() error {
		_, err := f.Post(t.Context(), service.AsUser(alice.ID), c.ID, key, public("hello"))
		return err
	}
	must(t, post())
	f.exec("UPDATE submissions SET note_id = ''")
	wantError(t, "just now", post(), service.ErrStillSending)
	f.exec("UPDATE submissions SET created_at = now() - interval '3 minutes'")
	wantError(t, "later", post(), misskey.ErrOutcomeUnknown)
	wantPosts(t, "interrupted", f.server, "ali: hello")

	must(t, f.CleanUp(t.Context()))
	wantError(t, "remembered", post(), misskey.ErrOutcomeUnknown)
	f.exec("UPDATE submissions SET created_at = now() - interval '8 days'")
	must(t, f.CleanUp(t.Context()))
	var left int
	f.scan(&left, "SELECT count(*) FROM submissions")
	if left != 0 {
		t.Errorf("%d keys are left", left)
	}
}

// Whoever closes the tab has still posted the note, and mikao knows it.
func TestPostGoesOnWithoutTheCaller(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	key := service.NewSubmissionKey()
	ctx, cancel := context.WithCancel(t.Context())
	f.server.Before("notes/create", cancel)
	_, err := f.Post(ctx, service.AsUser(alice.ID), c.ID, key, public("hello"))
	must(t, err)
	_, err = f.Post(t.Context(), service.AsUser(alice.ID), c.ID, key, public("hello"))
	must(t, err)
	wantPosts(t, "given up", f.server, "ali: hello")
}

// After a clear refusal nothing was posted, so the same key serves for the
// next attempt, also with a text that was corrected.
func TestRefusedPostCanBeRepeated(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	key := service.NewSubmissionKey()
	for name, test := range map[string]struct {
		failure misskeytest.FakeFailure
		want    error
	}{
		"limit":     {misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 60}, misskey.ErrRateLimited},
		"words":     {misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "CONTAINS_PROHIBITED_WORDS"}, service.ErrProhibitedWords},
		"mentions":  {misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "CONTAINS_TOO_MANY_MENTIONS"}, service.ErrTooManyMentions},
		"moved":     {misskeytest.FakeFailure{Status: http.StatusForbidden, Code: "YOUR_ACCOUNT_MOVED"}, misskey.ErrAccountMoved},
		"suspended": {misskeytest.FakeFailure{Status: http.StatusForbidden, Code: "YOUR_ACCOUNT_SUSPENDED"}, misskey.ErrAccountSuspended},
		"another":   {misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "SOMETHING_NEW"}, misskey.ErrRefused},
	} {
		f.server.Fail("notes/create", test.failure)
		_, err := f.Post(t.Context(), actor, c.ID, key, public("hello"))
		wantError(t, name, err, test.want)
	}
	f.server.Fail("notes/create", misskeytest.FakeFailure{})
	_, err := f.Post(t.Context(), actor, c.ID, key, public("corrected"))
	must(t, err)
	wantPosts(t, "refused", f.server, "ali: corrected")
}

// The database tells nobody what was posted.
func TestSubmissionsHoldNoText(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	key := service.NewSubmissionKey()
	_, err := f.Post(t.Context(), commandLine, c.ID, key, public("a private thought"))
	must(t, err)
	var stored string
	f.scan(&stored, "SELECT s::text || a::text FROM submissions s, audit_log a WHERE a.action = 'connection.post'")
	for _, text := range []string{"private", key} {
		if strings.Contains(stored, text) {
			t.Errorf("found %q in %s", text, stored)
		}
	}
	if !strings.Contains(stored, "ali@"+f.server.Host) {
		t.Errorf("the audit log does not name the account: %s", stored)
	}
	// They end with the connection.
	_, err = f.RemoveConnection(t.Context(), commandLine, c.ID)
	must(t, err)
}

// What the server says about a note that it has made does not turn it into
// a failure.
func TestPostedNoteThatCannotBeShown(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, key := f.connect(alice, f.server, "ali")
	posted, err := f.Post(t.Context(), service.AsUser(alice.ID), c.ID, service.NewSubmissionKey(), public("my key is "+key))
	if err != nil || posted.ID == "" || posted.Note != nil {
		t.Errorf("got %+v, %v", posted, err)
	}
}
