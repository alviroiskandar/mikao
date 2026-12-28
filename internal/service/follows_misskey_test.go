//go:build misskey

package service_test

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// pair is two accounts on a server, both connected.
type pair struct {
	*onMisskey
	mine, theirs misskeytest.Account
	me, them     service.Connection
}

func eachPair(t *testing.T, f func(t *testing.T, p *pair)) {
	t.Helper()
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		m.cache(redistest.New(t), slog.New(slog.DiscardHandler))
		other := m.in.NewAccount(t)
		me, err := m.connectKey(m.account.Token)
		must(t, err)
		them, err := m.connectKey(other.Token)
		must(t, err)
		f(t, &pair{m, m.account, other, me, them})
	})
}

// update changes the profile of the other account.
func (p *pair) update(params map[string]any) {
	p.t.Helper()
	must(p.t, p.in.Call(p.t.Context(), p.theirs.NativeToken, "i/update", params, nil))
}

// see reads a profile through a connection, as its page shows it.
func (p *pair) see(as service.Connection, username string) api.Profile {
	p.t.Helper()
	found, err := p.ReadProfile(p.t.Context(), p.actor, as.ID, service.UserName{Username: username})
	must(p.t, err)
	return api.NewProfile(found)
}

func TestMisskeyFollowLockedUser(t *testing.T) {
	eachPair(t, func(t *testing.T, p *pair) {
		p.update(map[string]any{"isLocked": true})
		them, me := service.UserRef{ID: p.theirs.ID}, service.UserRef{ID: p.mine.ID}
		change := func(call func() (*service.Profile, error)) api.Relation {
			t.Helper()
			after, err := call()
			must(t, err)
			if after == nil {
				t.Fatal("the profile was not read")
			}
			return *api.NewProfile(*after).Relation
		}
		ask := func() (*service.Profile, error) { return p.Follow(t.Context(), p.actor, p.me.ID, them) }
		requests := func() []string {
			t.Helper()
			page, err := p.ReadFollowRequests(t.Context(), p.actor, p.them.ID, service.PageRequest{})
			must(t, err)
			names := []string{}
			for _, u := range page.Items {
				names = append(names, u.Username)
			}
			return names
		}

		if own := p.see(p.them, p.theirs.Username); !own.Self || own.FollowRequests || !own.Locked || own.Relation != nil ||
			own.SettingsURL != p.in.URL+"/settings/profile" {
			t.Errorf("before: got %+v", own)
		}
		if got := change(ask); got != (api.Relation{Requested: true}) {
			t.Errorf("asking: got %+v", got)
		}
		wantIDs(t, "requests", requests(), p.mine.Username)
		if got := *p.see(p.them, p.mine.Username).Relation; got != (api.Relation{Requests: true}) {
			t.Errorf("being asked: got %+v", got)
		}

		must(t, p.RejectFollowRequest(t.Context(), p.actor, p.them.ID, me))
		wantIDs(t, "requests after rejecting", requests())
		wantError(t, "rejecting again", p.RejectFollowRequest(t.Context(), p.actor, p.them.ID, me), service.ErrNoFollowRequest)
		wantError(t, "accepting what was rejected", p.AcceptFollowRequest(t.Context(), p.actor, p.them.ID, me), service.ErrNoFollowRequest)
		// The other account's cache knows nothing of the refusal, but a
		// change makes it ask again.
		cancel := func() (*service.Profile, error) {
			return p.CancelFollowRequest(t.Context(), p.actor, p.me.ID, them)
		}
		if got := change(cancel); got != (api.Relation{}) {
			t.Errorf("after the refusal: got %+v", got)
		}

		change(ask)
		if got := change(cancel); got != (api.Relation{}) {
			t.Errorf("cancelling: got %+v", got)
		}
		wantIDs(t, "requests after cancelling", requests())

		change(ask)
		// Misskey tells of requests with the account's own profile.
		must(t, p.with(p.them, func(ctx context.Context, a *service.ActiveAccount) error { a.Changed(ctx); return nil }))
		if !p.see(p.them, p.theirs.Username).FollowRequests {
			t.Error("one's own profile does not tell of the request")
		}
		must(t, p.AcceptFollowRequest(t.Context(), p.actor, p.them.ID, me))
		if p.see(p.them, p.theirs.Username).FollowRequests {
			t.Error("one's own profile still tells of a request")
		}
		if got := *p.see(p.them, p.mine.Username).Relation; got != (api.Relation{Followed: true}) {
			t.Errorf("being followed: got %+v", got)
		}
		if got := change(ask); got != (api.Relation{Following: true}) {
			t.Errorf("following again: got %+v", got)
		}
		if got := change(func() (*service.Profile, error) { return p.Unfollow(t.Context(), p.actor, p.me.ID, them) }); got != (api.Relation{}) {
			t.Errorf("unfollowing: got %+v", got)
		}
	})
}

func TestMisskeyProfile(t *testing.T) {
	eachPair(t, func(t *testing.T, p *pair) {
		p.update(map[string]any{
			"name": "Somebody", "description": "**hello**", "location": "Here", "birthday": "2000-02-29", "isBot": true,
			"fields": []map[string]string{{"name": "site", "value": "https://a.example"}},
		})
		got := p.see(p.me, p.theirs.Username)
		if got.User.Name != "Somebody" || got.Description != "**hello**" || got.Location != "Here" || got.Birthday != "2000-02-29" || !got.User.IsBot ||
			!slices.Equal(got.Fields, []api.ProfileField{{Name: "site", Value: "https://a.example"}}) || got.Moved || got.Suspended ||
			got.CreatedAt == nil || got.URL != p.in.URL+"/@"+p.theirs.Username || got.Acct != p.theirs.Username {
			t.Errorf("got %+v", got)
		}
		_, err := p.ReadProfile(t.Context(), p.actor, p.me.ID, service.UserName{Username: "nobody_has_this"})
		wantError(t, "missing", err, misskey.ErrNotFound)

		must(t, p.in.Call(t.Context(), p.theirs.NativeToken, "blocking/create", map[string]string{"userId": p.mine.ID}, nil))
		_, err = p.Follow(t.Context(), p.actor, p.me.ID, service.UserRef{ID: p.theirs.ID})
		wantError(t, "blocked", err, service.ErrBlocked)
		if got := p.see(p.me, p.theirs.Username); !got.Relation.Blocked {
			t.Errorf("got %+v", got.Relation)
		}
		_, err = p.Follow(t.Context(), p.actor, p.them.ID, service.UserRef{ID: p.mine.ID})
		wantError(t, "blocking", err, service.ErrBlocking)
	})
}

func TestMisskeyHiddenLists(t *testing.T) {
	eachPair(t, func(t *testing.T, p *pair) {
		them := service.UserRef{Name: service.UserName{Username: p.theirs.Username}}
		_, err := p.Follow(t.Context(), p.actor, p.me.ID, them)
		must(t, err)
		_, err = p.Follow(t.Context(), p.actor, p.them.ID, service.UserRef{ID: p.mine.ID})
		must(t, err)
		read := func(as service.Connection, list service.FollowList) (names []string, err error) {
			page, err := p.ReadFollows(t.Context(), p.actor, as.ID, them, list, service.PageRequest{})
			for _, u := range page.Items {
				names = append(names, u.Username)
			}
			return names, err
		}
		shown := func(what string, as service.Connection, list service.FollowList) {
			t.Helper()
			names, err := read(as, list)
			must(t, err)
			wantIDs(t, what, names, p.mine.Username)
		}
		p.update(map[string]any{"followersVisibility": "private", "followingVisibility": "followers"})
		must(t, p.with(p.me, func(ctx context.Context, a *service.ActiveAccount) error { a.Changed(ctx); return nil }))
		_, err = read(p.me, service.ListFollowers)
		wantError(t, "private", err, service.ErrListHidden)
		shown("for followers", p.me, service.ListFollowing)
		shown("one's own", p.them, service.ListFollowers)
		if got := p.see(p.me, p.theirs.Username); got.FollowersCount != nil || got.FollowingCount == nil || *got.FollowingCount != 1 {
			t.Errorf("the counts are %v and %v", got.FollowersCount, got.FollowingCount)
		}

		after, err := p.Unfollow(t.Context(), p.actor, p.me.ID, them)
		must(t, err)
		if got := api.NewProfile(*after); got.FollowersCount != nil || got.FollowingCount != nil {
			t.Errorf("the counts are %v and %v", got.FollowersCount, got.FollowingCount)
		}
		_, err = read(p.me, service.ListFollowing)
		wantError(t, "for followers, to another", err, service.ErrListHidden)
	})
}

func TestMisskeyUserNotes(t *testing.T) {
	eachPair(t, func(t *testing.T, p *pair) {
		var theirs struct {
			CreatedNote struct{ ID string }
		}
		must(t, p.in.Call(t.Context(), p.theirs.Token, "notes/create", map[string]any{"text": "question"}, &theirs))
		first := p.post(map[string]any{"text": "first"})
		toThem := p.post(map[string]any{"text": "to them", "replyId": theirs.CreatedNote.ID})
		toMyself := p.post(map[string]any{"text": "to myself", "replyId": first})
		last := p.post(map[string]any{"text": "last"})
		read := func(withReplies bool, r service.NotesRequest) []string {
			t.Helper()
			page, err := p.ReadUserNotes(t.Context(), p.actor, p.them.ID, service.UserRef{ID: p.mine.ID}, withReplies, r)
			must(t, err)
			return noteIDs(page.Notes)
		}
		eventually(t, "the notes", func() bool { return len(read(true, service.NotesRequest{})) == 4 })
		wantIDs(t, "with replies", read(true, service.NotesRequest{}), last, toMyself, toThem, first)
		wantIDs(t, "without", read(false, service.NotesRequest{}), last, toMyself, first)
		wantIDs(t, "without, older", read(false, service.NotesRequest{Until: last}), toMyself, first)
		wantIDs(t, "without, newer", read(false, service.NotesRequest{Since: first}), last, toMyself)
		wantIDs(t, "with, newer", read(true, service.NotesRequest{Since: first}), last, toMyself, toThem)
	})
}
