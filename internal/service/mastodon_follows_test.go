package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"uuid"

	"mikao/internal/api"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

type user = mastodontest.FakeUser

type changeFollow = func(context.Context, service.Actor, uuid.UUID, service.UserRef) (*service.Profile, error)

func named(name, host string) service.UserRef {
	return service.UserRef{Name: service.UserName{Username: name, Host: host}}
}

// standing is how the account and a user stand after an operation, by what
// that has returned.
func standing(t *testing.T, p *service.Profile) api.Relation {
	t.Helper()
	change := api.NewFollowChange(p)
	if change.Profile == nil || change.Profile.Relation == nil {
		t.Fatalf("got %+v", change)
	}
	return *change.Profile.Relation
}

func TestMastodonFollowing(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	// Answers may come from the cache, which must not hide a change.
	f.Service = f.process(service.WithCache(redistest.New(t), quiet()))
	ctx, as, id := t.Context(), f.owner, f.c.ID
	f.mastodon.AddUsers(user{Acct: "open"}, user{Acct: "locked", More: map[string]any{"locked": true}}, user{Acct: "far@far.example"})
	open, locked, far := named("open", ""), named("locked", ""), named("far", "far.example")

	for _, c := range []struct {
		what  string
		do    changeFollow
		whom  service.UserRef
		want  api.Relation
		first func()
	}{
		{"follow", f.Follow, open, api.Relation{Following: true}, nil},
		{"follow again", f.Follow, open, api.Relation{Following: true}, nil},
		{"unfollow", f.Unfollow, open, api.Relation{}, nil},
		{"unfollow again", f.Unfollow, open, api.Relation{}, nil},
		{"ask", f.Follow, locked, api.Relation{Requested: true}, nil},
		{"ask again", f.Follow, locked, api.Relation{Requested: true}, nil},
		{"take back", f.CancelFollowRequest, locked, api.Relation{}, nil},
		{"take back again", f.CancelFollowRequest, locked, api.Relation{}, nil},
		// Mastodon answers that they are followed.
		{"on another server", f.Follow, far, api.Relation{Requested: true}, nil},
		// The request was accepted, and mikao has not heard of it.
		{"take back what was accepted", f.CancelFollowRequest, far, api.Relation{Following: true}, func() {
			f.mastodon.Relate("far@far.example", map[string]any{"following": true, "requested": false})
		}},
	} {
		if c.first != nil {
			c.first()
		}
		p, err := c.do(ctx, as, id, c.whom)
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if got := standing(t, p); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.what, got, c.want)
		}
	}
}

// userID is the id of a user on the server.
func (f *reading) userID(u service.UserName) string {
	f.t.Helper()
	p, err := f.ReadProfile(f.t.Context(), f.owner, f.c.ID, u)
	must(f.t, err)
	return p.User.ID
}

func TestMastodonFollowCalls(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "bob", More: map[string]any{"locked": true}})
	bob := service.UserRef{ID: f.userID(service.UserName{Username: "bob"})}
	path := "/api/v1/accounts/" + bob.ID
	const relations = "/api/v1/accounts/relationships"
	f.mastodon.Calls()

	for _, c := range []struct {
		what string
		do   changeFollow
		want []string
	}{
		{"follow", f.Follow, []string{"POST " + path + "/follow", path, relations}},
		{"cancel", f.CancelFollowRequest, []string{relations, "POST " + path + "/unfollow", path, relations}},
		{"cancel nothing", f.CancelFollowRequest, []string{relations, path, relations}},
		{"unfollow", f.Unfollow, []string{"POST " + path + "/unfollow", path, relations}},
	} {
		_, err := c.do(t.Context(), f.owner, f.c.ID, bob)
		must(t, err)
		f.wantCalls(c.what, c.want...)
	}
}

func TestMastodonFollowRefused(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	moved := map[string]any{"moved": map[string]any{"id": "77", "username": "new", "acct": "new"}}
	f.mastodon.AddUsers(
		user{Acct: "blocking", Relation: map[string]any{"blocking": true}}, user{Acct: "blocked", Relation: map[string]any{"blocked_by": true}},
		user{Acct: "domain@bad.example", Relation: map[string]any{"domain_blocking": true}},
		user{Acct: "moved", More: moved}, user{Acct: "followed", More: moved, Relation: map[string]any{"following": true}}, user{Acct: "bob"},
	)
	follow := func(u service.UserRef) (*service.Profile, error) { return f.Follow(t.Context(), f.owner, f.c.ID, u) }
	for _, c := range []struct {
		whom service.UserRef
		want error
	}{
		{named("blocking", ""), service.ErrBlocking}, {named("blocked", ""), service.ErrBlocked},
		{named("domain", "bad.example"), service.ErrServerBlocked}, {named("moved", ""), service.ErrUserMoved},
	} {
		_, err := follow(c.whom)
		wantError(t, c.whom.Name.String(), err, c.want)
	}
	// Mastodon refuses this one too, though nothing had to change.
	p, err := follow(named("followed", ""))
	must(t, err)
	if !standing(t, p).Following {
		t.Error("one who is followed and has moved is not followed any more")
	}
	bad, err := f.ReadProfile(t.Context(), f.owner, f.c.ID, service.UserName{Username: "domain", Host: "bad.example"})
	must(t, err)
	if r := api.NewProfile(bad).Relation; !r.ServerBlocked || r.Blocking {
		t.Errorf("got %+v", r)
	}

	f.mastodon.LimitFollows(true, false)
	_, err = follow(named("bob", ""))
	wantError(t, "too many in all", err, service.ErrFollowLimit)
	f.mastodon.LimitFollows(false, true)
	_, err = follow(named("bob", ""))
	wantError(t, "too many today", err, misskey.ErrRateLimited)
	var limited *misskey.Error
	if !errors.As(err, &limited) || limited.RetryAfter.Hours() < 4 {
		t.Errorf("got %+v", limited)
	}
}

// Without a clear answer, mikao says so, and does nothing again.
func TestMastodonFollowUnclear(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "bob", More: map[string]any{"locked": true}})
	f.mastodon.AskToFollow("eve")
	bob, eve := service.UserRef{ID: f.userID(service.UserName{Username: "bob"})}, service.UserRef{ID: f.userID(service.UserName{Username: "eve"})}
	path := "/api/v1/accounts/" + bob.ID
	f.mastodon.FailAfter(path+"/follow", 503)
	f.mastodon.FailAfter("/api/v1/follow_requests/"+eve.ID+"/authorize", 500)
	f.mastodon.Calls()

	_, err := f.Follow(t.Context(), f.owner, f.c.ID, bob)
	wantError(t, "follow", err, misskey.ErrOutcomeUnknown)
	f.wantCalls("follow", "POST "+path+"/follow")
	p, err := f.ReadProfile(t.Context(), f.owner, f.c.ID, service.UserName{Username: "bob"})
	must(t, err)
	if !standing(t, &p).Requested {
		t.Error("the profile does not show what became of it")
	}
	f.mastodon.Calls()
	err = f.AcceptFollowRequest(t.Context(), f.owner, f.c.ID, eve)
	wantError(t, "accept", err, misskey.ErrOutcomeUnknown)
	f.wantCalls("accept", "POST /api/v1/follow_requests/"+eve.ID+"/authorize")

	// It was made, and only the state afterwards is not known.
	f.mastodon.FailAfter(path+"/follow", 0)
	f.mastodon.Fail(path, 500)
	if p, err := f.Follow(t.Context(), f.owner, f.c.ID, bob); err != nil || p != nil {
		t.Errorf("got %+v, %v", p, err)
	}
}

func TestMastodonFollowRequests(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "../x"}, user{Acct: "nobody"})
	var names []string
	for i := range 5 {
		names = append(names, fmt.Sprintf("u%d", i))
	}
	f.mastodon.AskToFollow(names[:2]...)
	f.mastodon.AskToFollow("../x") // a name that is none
	f.mastodon.AskToFollow(names[2:]...)
	slices.Reverse(names)

	read := func(limit int) (got []string) {
		t.Helper()
		for r := (service.PageRequest{Limit: limit}); ; {
			page, err := f.ReadFollowRequests(t.Context(), f.owner, f.c.ID, r)
			must(t, err)
			for _, u := range page.Items {
				got = append(got, u.Username)
			}
			if page.Next == "" {
				return got
			}
			r.After = page.Next
		}
	}
	if got := read(2); !slices.Equal(got, names) {
		t.Errorf("got %v", got)
	}
	f.wantCalls("three parts", "/api/v1/follow_requests", "/api/v1/follow_requests", "/api/v1/follow_requests")

	byName := func(name string) service.UserRef {
		return service.UserRef{ID: f.userID(service.UserName{Username: name})}
	}
	accepted, rejected := byName("u1"), byName("u2")
	f.mastodon.Calls()
	must(t, f.AcceptFollowRequest(t.Context(), f.owner, f.c.ID, accepted))
	must(t, f.RejectFollowRequest(t.Context(), f.owner, f.c.ID, rejected))
	f.wantCalls("the answers", "POST /api/v1/follow_requests/"+accepted.ID+"/authorize", "POST /api/v1/follow_requests/"+rejected.ID+"/reject")
	for _, u := range []service.UserRef{accepted, rejected, byName("nobody")} {
		wantError(t, "accept again", f.AcceptFollowRequest(t.Context(), f.owner, f.c.ID, u), service.ErrNoFollowRequest)
		wantError(t, "reject again", f.RejectFollowRequest(t.Context(), f.owner, f.c.ID, u), service.ErrNoFollowRequest)
	}
	if got := read(0); !slices.Equal(got, []string{"u4", "u3", "u0"}) {
		t.Errorf("got %v", got)
	}
	p, err := f.ReadProfile(t.Context(), f.owner, f.c.ID, service.UserName{Username: "u1"})
	must(t, err)
	if r := standing(t, &p); !r.Followed || r.Requests {
		t.Errorf("got %+v", r)
	}
}
