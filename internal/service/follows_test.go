package service_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// relation reads how an account and a user stand, as the page does.
func (c *connected) relation(connection service.Connection, username string) string {
	c.t.Helper()
	p, err := c.ReadProfile(c.t.Context(), service.AsUser(connection.OwnerID), connection.ID, service.UserName{Username: username})
	must(c.t, err)
	return relationOf(&p)
}

func relationOf(p *service.Profile) string {
	switch {
	case p == nil:
		return "unknown"
	case *p.User.IsFollowing:
		return "follows"
	case p.User.HasPendingRequestFromMe:
		return "asks"
	}
	return "none"
}

func TestFollow(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.AddUsers(misskeytest.FakeUser{Username: "shy", Locked: true})
	type operation func(service.UserRef) (*service.Profile, error)
	follow := operation(func(u service.UserRef) (*service.Profile, error) { return f.Follow(t.Context(), actor, c.ID, u) })
	unfollow := operation(func(u service.UserRef) (*service.Profile, error) { return f.Unfollow(t.Context(), actor, c.ID, u) })
	cancel := operation(func(u service.UserRef) (*service.Profile, error) {
		return f.CancelFollowRequest(t.Context(), actor, c.ID, u)
	})
	for _, step := range []struct {
		what   string
		change operation
		user   string
		want   string
		calls  []string
	}{
		{"follow", follow, "uma", "follows", []string{"following/create", "users/show"}},
		{"again", follow, "uma", "follows", []string{"following/create", "users/show"}},
		{"nothing to cancel, since it was accepted", cancel, "uma", "follows", []string{"following/requests/cancel", "users/show"}},
		{"unfollow", unfollow, "uma", "none", []string{"following/delete", "users/show"}},
		{"unfollow again", unfollow, "uma", "none", []string{"following/delete", "users/show"}},
		{"ask", follow, "shy", "asks", []string{"following/create", "users/show"}},
		{"unfollowing keeps the request", unfollow, "shy", "asks", []string{"following/delete", "users/show"}},
		{"cancel", cancel, "shy", "none", []string{"following/requests/cancel", "users/show"}},
	} {
		f.relation(c, step.user) // so that the cache has it
		f.server.Calls()
		p, err := step.change(ref(step.user))
		must(t, err)
		if got := relationOf(p); got != step.want {
			t.Errorf("%s: got %s", step.what, got)
		}
		if calls := f.server.Calls(); !slices.Equal(calls, step.calls) {
			t.Errorf("%s: the server was asked %v", step.what, calls)
		}
		if got := f.relation(c, step.user); got != step.want {
			t.Errorf("%s: the page shows %s", step.what, got)
		}
	}
	p, err := follow(service.UserRef{Name: service.UserName{Username: "SHY"}})
	must(t, err)
	if relationOf(p) != "asks" {
		t.Errorf("by name: got %+v", p)
	}
	_, err = follow(ref("ali"))
	wantInputError(t, "oneself", err, "user", "itself")
}

func TestFollowFails(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	c, key := f.connect(alice, f.server, "ali")
	follow := func(user string) (*service.Profile, error) {
		return f.Follow(t.Context(), service.AsUser(alice.ID), c.ID, ref(user))
	}
	f.server.AddUsers(
		misskeytest.FakeUser{Username: "foe", More: map[string]any{"isBlocked": true}},
		misskeytest.FakeUser{Username: "pest", More: map[string]any{"isBlocking": true}},
	)
	_, err := follow("foe")
	wantError(t, "blocked", err, service.ErrBlocked)
	_, err = follow("pest")
	wantError(t, "blocking", err, service.ErrBlocking)

	f.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 1800})
	_, err = follow("uma")
	var limited *misskey.Error
	if !errors.As(err, &limited) || !errors.Is(err, misskey.ErrRateLimited) || limited.RetryAfter.Minutes() != 30 {
		t.Errorf("the limit: got %v", err)
	}

	// The server follows them and then breaks down. What is cached must
	// not hide that.
	f.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	if got := f.relation(c, "uma"); got != "none" {
		t.Errorf("before: got %s", got)
	}
	f.server.AddFollow("ali", "uma")
	_, err = follow("uma")
	wantError(t, "broken", err, misskey.ErrOutcomeUnknown)
	if got := f.relation(c, "uma"); got != "follows" {
		t.Errorf("after an unknown outcome, the page shows %s", got)
	}

	// The change was made, whatever happens to reading the profile.
	f.server.Fail("following/create", misskeytest.FakeFailure{})
	f.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	p, err := follow("vic")
	if p != nil || err != nil {
		t.Errorf("got %+v, %v", p, err)
	}
	// But it is a failure if there was nothing to change either.
	for _, change := range []func() (*service.Profile, error){
		func() (*service.Profile, error) { return follow("vic") },
		func() (*service.Profile, error) {
			return f.Unfollow(t.Context(), service.AsUser(alice.ID), c.ID, ref("tom"))
		},
		func() (*service.Profile, error) {
			return f.CancelFollowRequest(t.Context(), service.AsUser(alice.ID), c.ID, ref("tom"))
		},
	} {
		p, err := change()
		if wantError(t, "nothing changed", err, misskey.ErrUnavailable); p != nil {
			t.Errorf("got %+v", p)
		}
	}
	f.server.Fail("users/show", misskeytest.FakeFailure{})
	if got := f.relation(c, "vic"); got != "follows" {
		t.Errorf("got %s", got)
	}

	f.server.Revoke(key)
	_, err = follow("tom")
	wantError(t, "refused key", err, misskey.ErrKeyRefused)
	f.wantState(c.ID, "invalid")
}

func TestFollowRequests(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	for _, name := range []string{"bo", "cy", "di", "ed"} {
		f.server.AddFollowRequest(name, "ali")
	}
	f.server.AddFollowRequest("bo", "uma") // It is not the account's.
	read := func(r service.PageRequest) ([]string, string) {
		t.Helper()
		page, err := f.ReadFollowRequests(t.Context(), actor, c.ID, r)
		must(t, err)
		names := []string{}
		for _, u := range page.Items {
			names = append(names, u.Username)
		}
		return names, page.Next
	}
	waiting := func() bool {
		t.Helper()
		p, err := f.ReadProfile(t.Context(), actor, c.ID, service.UserName{Username: "ali"})
		must(t, err)
		return p.User.HasFollowRequests
	}
	names, next := read(service.PageRequest{Limit: 3})
	wantIDs(t, "requests", names, "ed", "di", "cy")
	names, next = read(service.PageRequest{Limit: 3, After: next})
	wantIDs(t, "more", names, "bo")
	if next != "" || !waiting() {
		t.Errorf("it continues at %q", next)
	}

	must(t, f.AcceptFollowRequest(t.Context(), actor, c.ID, ref("bo")))
	must(t, f.RejectFollowRequest(t.Context(), actor, c.ID, ref("cy")))
	// The request of a suspended user can be turned down too.
	f.server.AddUsers(misskeytest.FakeUser{Username: "ed"})
	f.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusNotFound, Code: "NO_SUCH_USER"})
	must(t, f.RejectFollowRequest(t.Context(), actor, c.ID, ref("ed")))
	f.server.Fail("users/show", misskeytest.FakeFailure{})
	must(t, f.AcceptFollowRequest(t.Context(), actor, c.ID, service.UserRef{Name: service.UserName{Username: "di"}}))
	if names, _ := read(service.PageRequest{}); len(names) != 0 || waiting() {
		t.Errorf("left: %v", names)
	}
	page, err := f.ReadFollows(t.Context(), actor, c.ID, ref("ali"), service.ListFollowers, service.PageRequest{})
	must(t, err)
	if len(page.Items) != 2 || page.Items[0].Username != "di" || page.Items[1].Username != "bo" {
		t.Errorf("the followers are %+v", page.Items)
	}
	for _, name := range []string{"bo", "cy"} {
		wantError(t, name, f.AcceptFollowRequest(t.Context(), actor, c.ID, ref(name)), service.ErrNoFollowRequest)
		wantError(t, name, f.RejectFollowRequest(t.Context(), actor, c.ID, ref(name)), service.ErrNoFollowRequest)
	}
}

func TestFollowingIsRecordedForTheCommandLine(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.AddFollowRequest("bo", "ali")
	f.server.AddFollowRequest("cy", "ali")
	ctx := t.Context()
	bob := service.UserRef{Name: service.UserName{Username: "bo"}}
	for want, use := range map[string]func(service.Actor) error{
		"connection.read_profile": func(actor service.Actor) error {
			_, err := f.ReadUserNotes(ctx, actor, c.ID, bob, false, service.NotesRequest{})
			return err
		},
		"connection.follow": func(actor service.Actor) error {
			_, err := f.Follow(ctx, actor, c.ID, bob)
			return err
		},
		"connection.unfollow": func(actor service.Actor) error {
			_, err := f.Unfollow(ctx, actor, c.ID, bob)
			return err
		},
		"connection.cancel_follow_request": func(actor service.Actor) error {
			_, err := f.CancelFollowRequest(ctx, actor, c.ID, bob)
			return err
		},
		"connection.read_follow_requests": func(actor service.Actor) error {
			_, err := f.ReadFollowRequests(ctx, actor, c.ID, service.PageRequest{})
			return err
		},
	} {
		before := f.countAudit()
		must(t, use(service.AsUser(alice.ID)))
		if n := f.countAudit(); n != before {
			t.Errorf("%s: %d entries for the owner", want, n-before)
		}
		must(t, use(commandLine))
		var got string
		f.scan(&got, "SELECT action FROM audit_log ORDER BY id DESC LIMIT 1")
		if n := f.countAudit(); got != want || n != before+1 {
			t.Errorf("recorded %s, %d entries, want one of %s", got, n-before, want)
		}
	}
	last := func() (action string) {
		f.scan(&action, "SELECT action FROM audit_log ORDER BY id DESC LIMIT 1")
		return action
	}
	must(t, f.AcceptFollowRequest(ctx, commandLine, c.ID, bob))
	if got := last(); got != "connection.accept_follow_request" {
		t.Errorf("recorded %s", got)
	}
	must(t, f.RejectFollowRequest(ctx, commandLine, c.ID, ref("cy")))
	if got := last(); got != "connection.reject_follow_request" {
		t.Errorf("recorded %s", got)
	}
}
