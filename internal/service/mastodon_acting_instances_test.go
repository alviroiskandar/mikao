//go:build mastodon

package service_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/api"
	"mikao/internal/mastodon"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/secret"
	"mikao/internal/service"
)

type before struct {
	c     service.Connection
	token string
}

// connectBefore makes a connection as mikao has made them when it only read:
// with an application and a token for that alone.
func connectBefore(t *testing.T, f *connected, in *mastodontest.Instance, owner service.User, username string) before {
	t.Helper()
	scopes := strings.Join(mastodon.ReadScopes, " ")
	token, err := in.NewToken(t.Context(), username, scopes)
	must(t, err)
	return before{insertConnection(t, f, in, owner, username, in.URL, scopes, token, "{read:account}"), token}
}

// insertConnection connects an account without asking its server. mikao then
// calls it at origin.
func insertConnection(t *testing.T, f *connected, in *mastodontest.Instance, owner service.User, username, origin, scopes, token, permissions string) service.Connection {
	t.Helper()
	i := slices.IndexFunc(in.Users, func(a mastodontest.Account) bool { return a.Username == username })
	encrypt := func(text string, place []byte) secret.Value {
		t.Helper()
		value, err := secret.NewKeyring(f.keyFile).Encrypt([]byte(text), place)
		must(t, err)
		return value
	}
	app, id := uuid.NewV7(), uuid.NewV7()
	appSecret, key := encrypt(in.App.ClientSecret, append([]byte("oauth application "), app[:]...)), encrypt(token, id[:])
	f.exec(`INSERT INTO oauth_apps (id, owner_id, origin, callback, scopes, client_id, encrypted_secret, encryption_key_id)
		VALUES ($1, $2, $3, 'urn:ietf:wg:oauth:2.0:oob', $4, $5, $6, $7)`, app, owner.ID, origin, scopes, in.App.ClientID, appSecret.Data, appSecret.KeyID)
	f.exec(`INSERT INTO connections (id, owner_id, origin, remote_id, username, display_name, avatar_url, encrypted_key, encryption_key_id,
			permissions_granted, permissions_missing, permissions_unknown, software, app_id)
		VALUES ($1, $2, $3, $4, $5, '', '', $6, $7, $9, '{}', '{}', 'mastodon', $8)`,
		id, owner.ID, origin, in.Users[i].ID, username, key.Data, key.KeyID, app, permissions)
	c, err := f.GetConnection(t.Context(), service.AsUser(owner.ID), id)
	must(t, err)
	return c
}

func checkBefore(t *testing.T, f *connected, in *mastodontest.Instance, owner service.User, b before) {
	t.Helper()
	ctx, as := t.Context(), service.AsUser(owner.ID)
	checked, err := f.CheckConnection(ctx, as, b.c.ID)
	if err != nil || checked.State != service.StateActive || !slices.Equal(checked.Lacks(), []misskey.Permission{
		"read:notifications", "write:notifications", "write:following", "write:notes", "write:drive", "write:reactions", "write:votes",
	}) {
		t.Errorf("got %+v, %v", checked, err)
	}
	_, err = f.ReadTimeline(ctx, as, b.c.ID, service.TimelineLocal, service.NotesRequest{})
	must(t, err)
	_, err = f.ReadFollowRequests(ctx, as, b.c.ID, service.PageRequest{})
	must(t, err)
	_, err = f.Follow(ctx, as, b.c.ID, service.UserRef{ID: in.Users[0].ID})
	wantError(t, "follow", err, service.ErrApprovalNeeded)
	// mikao is right that the server would refuse it.
	for _, path := range []string{"/api/v1/notifications", "/api/v1/notifications/unread_count", "/api/v2/notifications/policy"} {
		if err := in.Call(ctx, b.token, "GET", path, nil, nil); err == nil {
			t.Errorf("the old token can read %s", path)
		}
	}
}

// acting is an account that mikao uses, and another one that acts by itself.
type acting struct {
	t     *testing.T
	f     *connected
	in    *mastodontest.Instance
	as    service.Actor
	c     service.Connection
	mine  mastodontest.Account
	other mastodontest.Account
}

// call has an account do something without mikao.
func (a *acting) call(who mastodontest.Account, method, path string, params, out any) {
	a.t.Helper()
	must(a.t, a.in.Call(a.t.Context(), who.Token, method, path, params, out))
}

func (a *acting) relation(name service.UserName) api.Relation {
	a.t.Helper()
	p, err := a.f.ReadProfile(a.t.Context(), a.as, a.c.ID, name)
	must(a.t, err)
	return standing(a.t, &p)
}

func (a *acting) checkFollowing() {
	t, ctx := a.t, a.t.Context()
	t.Helper()
	dave, rita := named(a.other.Username, ""), named("rita", "remote.example")
	lock := func(on bool) {
		a.call(a.other, "PATCH", "/api/v1/accounts/update_credentials", map[string]any{"locked": on}, nil)
	}
	reset := func() {
		lock(false)
		for _, who := range [][2]mastodontest.Account{{a.mine, a.other}, {a.other, a.mine}} {
			for _, undo := range []string{"unblock", "unfollow"} {
				a.call(who[0], "POST", "/api/v1/accounts/"+who[1].ID+"/"+undo, nil, nil)
			}
		}
		a.call(a.mine, "DELETE", "/api/v1/domain_blocks", map[string]any{"domain": "remote.example"}, nil)
	}
	reset()
	defer reset()
	change := func(what string, do changeFollow, whom service.UserRef, want api.Relation) {
		t.Helper()
		p, err := do(ctx, a.as, a.c.ID, whom)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got := standing(t, p); got != want {
			t.Errorf("%s: got %+v, want %+v", what, got, want)
		}
	}
	change("follow", a.f.Follow, dave, api.Relation{Following: true})
	change("follow again", a.f.Follow, dave, api.Relation{Following: true})
	change("unfollow", a.f.Unfollow, dave, api.Relation{})
	change("unfollow again", a.f.Unfollow, dave, api.Relation{})

	lock(true)
	change("ask", a.f.Follow, dave, api.Relation{Requested: true})
	change("ask again", a.f.Follow, dave, api.Relation{Requested: true})
	change("take back", a.f.CancelFollowRequest, dave, api.Relation{})
	change("take back again", a.f.CancelFollowRequest, dave, api.Relation{})
	change("ask once more", a.f.Follow, dave, api.Relation{Requested: true})
	a.call(a.other, "POST", "/api/v1/follow_requests/"+a.mine.ID+"/authorize", nil, nil)
	change("take back what was accepted", a.f.CancelFollowRequest, dave, api.Relation{Following: true})
	lock(false)

	refused := func(what string, whom service.UserRef, want error) {
		t.Helper()
		_, err := a.f.Follow(ctx, a.as, a.c.ID, whom)
		wantError(t, what, err, want)
	}
	a.call(a.other, "POST", "/api/v1/accounts/"+a.mine.ID+"/block", nil, nil)
	refused("blocked", dave, service.ErrBlocked)
	if r := a.relation(dave.Name); !r.Blocked || r.Following {
		t.Errorf("blocked: got %+v", r)
	}
	a.call(a.other, "POST", "/api/v1/accounts/"+a.mine.ID+"/unblock", nil, nil)
	a.call(a.mine, "POST", "/api/v1/accounts/"+a.other.ID+"/block", nil, nil)
	refused("blocking", dave, service.ErrBlocking)
	a.call(a.mine, "POST", "/api/v1/accounts/"+a.other.ID+"/unblock", nil, nil)
	refused("moved", named("erin", ""), service.ErrUserMoved)

	// The server of rita never answers. Mastodon itself says that she is
	// followed.
	change("on another server", a.f.Follow, rita, api.Relation{Requested: true})
	change("take that back", a.f.CancelFollowRequest, rita, api.Relation{})
	a.call(a.mine, "POST", "/api/v1/domain_blocks", map[string]any{"domain": "remote.example"}, nil)
	refused("a blocked server", rita, service.ErrServerBlocked)
}

func (a *acting) checkRequests() {
	t, ctx := a.t, a.t.Context()
	t.Helper()
	dave := service.UserRef{ID: a.other.ID}
	waiting := func(want bool) {
		t.Helper()
		found, err := a.f.CountUnread(ctx, a.as)
		must(t, err)
		for _, u := range found {
			if u.Connection.ID == a.c.ID && (u.FollowRequests == nil || *u.FollowRequests != want) {
				t.Errorf("somebody asks to follow: got %+v, want %v", u, want)
			}
		}
		page, err := a.f.ReadFollowRequests(ctx, a.as, a.c.ID, service.PageRequest{})
		must(t, err)
		if want != (len(page.Items) == 1 && page.Items[0].ID == a.other.ID) || page.Next != "" {
			t.Errorf("got %+v", page)
		}
	}
	a.call(a.mine, "PATCH", "/api/v1/accounts/update_credentials", map[string]any{"locked": true}, nil)
	defer a.call(a.mine, "PATCH", "/api/v1/accounts/update_credentials", map[string]any{"locked": false}, nil)
	waiting(false)
	ask := func() { a.call(a.other, "POST", "/api/v1/accounts/"+a.mine.ID+"/follow", nil, nil) }
	ask()
	waiting(true)
	must(t, a.f.AcceptFollowRequest(ctx, a.as, a.c.ID, dave))
	waiting(false)
	if r := a.relation(service.UserName{Username: a.other.Username}); !r.Followed || r.Requests {
		t.Errorf("accepted: got %+v", r)
	}
	wantError(t, "accept again", a.f.AcceptFollowRequest(ctx, a.as, a.c.ID, dave), service.ErrNoFollowRequest)
	a.call(a.other, "POST", "/api/v1/accounts/"+a.mine.ID+"/unfollow", nil, nil)
	ask()
	must(t, a.f.RejectFollowRequest(ctx, a.as, a.c.ID, dave))
	wantError(t, "reject again", a.f.RejectFollowRequest(ctx, a.as, a.c.ID, dave), service.ErrNoFollowRequest)
	waiting(false)
}

func (a *acting) checkNotifications() {
	t, ctx := a.t, a.t.Context()
	t.Helper()
	type made struct {
		ID string `json:"id"`
	}
	read := func(r service.NotificationsRequest) api.NotificationPage {
		t.Helper()
		page, err := a.f.ReadNotifications(ctx, a.as, a.c.ID, r)
		must(t, err)
		return api.NewNotificationPage(page)
	}
	// The server makes them a moment after what they are about.
	waitFor := func(what string, done func(api.NotificationPage) bool) api.NotificationPage {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			page := read(service.NotificationsRequest{})
			if done(page) {
				return page
			}
			if time.Now().After(end) {
				t.Fatalf("%s: got %s", what, asText(page))
			}
		}
	}
	a.call(a.mine, "POST", "/api/v1/notifications/clear", nil, nil)
	defer a.call(a.mine, "POST", "/api/v1/notifications/clear", nil, nil)

	text := fmt.Sprintf("Some words %d", time.Now().UnixNano())
	var own, reply, direct made
	a.call(a.mine, "POST", "/api/v1/statuses", map[string]any{"status": text, "visibility": "public"}, &own)
	defer a.call(a.mine, "DELETE", "/api/v1/statuses/"+own.ID, nil, nil)
	a.call(a.other, "POST", "/api/v1/statuses/"+own.ID+"/favourite", nil, nil)
	a.call(a.other, "POST", "/api/v1/statuses/"+own.ID+"/reblog", nil, nil)
	a.call(a.other, "POST", "/api/v1/statuses", map[string]any{"status": "@carol yes " + text, "in_reply_to_id": own.ID}, &reply)
	defer a.call(a.other, "DELETE", "/api/v1/statuses/"+reply.ID, nil, nil)
	page := waitFor("three notifications", func(p api.NotificationPage) bool { return len(p.Items) == 3 })
	kinds := map[api.NotificationType]api.Notification{}
	for _, n := range page.Items {
		kinds[n.Type] = n
		if len(n.By) != 1 || n.By[0].User.Username != a.other.Username {
			t.Errorf("caused by %+v", n.By)
		}
	}
	for _, kind := range []api.NotificationType{"reaction", "renote"} {
		if n := kinds[kind]; n.Note == nil || n.Note.ID != own.ID || n.Note.Text != text {
			t.Errorf("%s: got %s", kind, asText(n))
		}
	}
	if n := kinds["reply"].Note; n == nil || n.ID != reply.ID || n.Reply == nil || n.Reply.Note == nil || n.Reply.Note.ID != own.ID {
		t.Errorf("the reply: got %s", asText(kinds["reply"]))
	}
	if *page.Unread != 3 || page.Next != nil {
		t.Errorf("got %d unread ones, next %v", *page.Unread, page.Next)
	}
	older := read(service.NotificationsRequest{Until: *page.Newest})
	newer, err := a.f.ReadNotifications(ctx, a.as, a.c.ID, service.NotificationsRequest{Since: page.Items[2].ID})
	must(t, err)
	if len(older.Items) != 2 || older.Items[0].ID != page.Items[1].ID || len(newer.Groups) != 2 || newer.Newest != *page.Newest {
		t.Errorf("before the newest: %s; after the oldest: %+v", asText(older), newer)
	}

	// The marker is what every program sees.
	mark := func(seen string) service.ReadMark {
		t.Helper()
		got, err := a.f.MarkNotificationsRead(ctx, a.as, a.c.ID, &seen)
		must(t, err)
		return got
	}
	marker := func() string {
		t.Helper()
		var found map[string]struct {
			ID string `json:"last_read_id"`
		}
		a.call(a.mine, "GET", "/api/v1/markers?timeline[]=notifications", nil, &found)
		return found["notifications"].ID
	}
	earlier := marker()
	if got := mark(page.Items[1].ID); got.Marked || got.Newer.Newest != *page.Newest || marker() != earlier {
		t.Errorf("with a newer one: got %+v, and the marker is at %s", got, marker())
	}
	if got := mark(*page.Newest); !got.Marked || marker() != *page.Newest || *read(service.NotificationsRequest{}).Unread != 0 {
		t.Errorf("got %+v, and the marker is at %s", got, marker())
	}
	const farther = "9000000000000000000"
	set := func(id string) {
		a.call(a.mine, "POST", "/api/v1/markers", map[string]any{"notifications": map[string]any{"last_read_id": id}}, nil)
	}
	set(farther)
	defer set(*page.Newest) // or nothing would be unread any more
	if mark(*page.Newest); marker() != farther {
		t.Errorf("the marker has gone back to %s", marker())
	}

	// Mastodon holds back a private mention by somebody whom the account does
	// not follow.
	a.call(a.other, "POST", "/api/v1/statuses", map[string]any{"status": "@carol psst " + text, "visibility": "direct"}, &direct)
	defer a.call(a.other, "DELETE", "/api/v1/statuses/"+direct.ID, nil, nil)
	page = waitFor("one that is held back", func(p api.NotificationPage) bool { return p.HeldBack != nil && *p.HeldBack.Users == 1 })
	if len(page.Items) != 3 || *page.HeldBack.Notifications < 1 {
		t.Errorf("got %s", asText(page))
	}
}
