//go:build mastodon

package mastodon

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/mastodontest"
	"mikao/internal/netguard"
)

func instanceClient(t *testing.T, in *mastodontest.Instance, token Secret) *Client {
	t.Helper()
	guard, err := netguard.New(strings.TrimPrefix(in.URL, "https://"))
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse(in.URL)
	if err != nil {
		t.Fatal(err)
	}
	return New(guard, origin, token)
}

// must fails the test unless a call succeeded.
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// approve has alice approve what a asks for, and returns the code.
func approve(t *testing.T, in *mastodontest.Instance, a Approval) Secret {
	t.Helper()
	back := must(in.Approve(t.Context(), "alice", instanceClient(t, in, Secret{}).ApprovalURL(a)))(t)
	if got := back.Query().Get("state"); got != a.State.Reveal() || !strings.HasPrefix(back.String(), a.RedirectURI) {
		t.Fatalf("came back to %s with the state %q", back.Path, got)
	}
	return NewSecret(back.Query().Get("code"))
}

func TestMastodonConnect(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		anonymous := instanceClient(t, in, Secret{})
		about := must(anonymous.CheckServer(ctx))(t)
		if about.Version != in.Version || about.AccountDomain != in.AccountDomain {
			t.Errorf("got %+v", about)
		}
		if c := about.Configuration; c.Statuses.MaxCharacters != 500 || c.Statuses.CharactersPerURL != 23 || c.Polls.MaxOptions != 4 ||
			c.MediaAttachments.ImageSizeLimit == 0 || c.TimelinesAccess.LiveFeeds.Local != FeedPublic || c.URLs.Streaming == "" {
			t.Errorf("got %+v", c)
		}
		_, err := anonymous.Me(ctx)
		checkError(t, err, ErrLoginNeeded)

		// The query is part of the address, and comes back with it.
		const back = "http://localhost:4100/settings/connections/back?app=1"
		app := must(anonymous.RegisterApp(ctx, NewApp{"mikao", back, ReadScopes}))(t)
		ask := func(scopes ...string) Approval {
			return Approval{App: app, RedirectURI: back, Scopes: scopes, State: RandomSecret(), Verifier: RandomSecret()}
		}

		if known, err := anonymous.KnowsApp(ctx, app); err != nil || !known {
			t.Errorf("the application: got %v, %v", known, err)
		}
		for _, unknown := range []App{{app.ClientID, RandomSecret()}, {"nobody", app.Secret}} {
			if known, err := anonymous.KnowsApp(ctx, unknown); err != nil || known {
				t.Errorf("another application: got %v, %v", known, err)
			}
		}

		a := ask(ReadScopes...)
		code := approve(t, in, a)
		// Whoever has only seen the way back cannot use the code.
		stolen := a
		stolen.Verifier = RandomSecret()
		_, err = anonymous.Redeem(ctx, stolen, code)
		if e := checked(t, err, ErrRefused); e.Code != "invalid_grant" {
			t.Errorf("got %+v", e)
		}
		grant := must(anonymous.Redeem(ctx, a, code))(t)
		if !slices.Equal(slices.Sorted(slices.Values(grant.Scopes)), ReadScopes) {
			t.Errorf("got the scopes %v", grant.Scopes)
		}
		_, err = anonymous.Redeem(ctx, a, code)
		checkError(t, err, ErrRefused)

		client := instanceClient(t, in, grant.Token)
		if me := must(client.Me(ctx))(t); me.ID != in.Users[0].ID || me.Username != "alice" || me.Source.Privacy == "" {
			t.Errorf("got %+v", me)
		}
		checkReadScopes(t, client, in.Users[1].ID)

		// An application gets the same token again for the same scopes, so
		// revoking one ends all that it has got.
		a = ask(ReadScopes...)
		if again := must(anonymous.Redeem(ctx, a, approve(t, in, a)))(t); again.Token.Reveal() != grant.Token.Reveal() {
			t.Error("got another token")
		}

		few := ask("read:accounts")
		limited := instanceClient(t, in, must(anonymous.Redeem(ctx, few, approve(t, in, few)))(t).Token)
		must(limited.Me(ctx))(t)
		_, err = limited.HomeTimeline(ctx, Paging{})
		checkError(t, err, ErrScopeMissing)
		if err := limited.RevokeToken(ctx, app); err != nil {
			t.Error(err)
		}

		// Only the application that got the token can revoke it.
		err = client.RevokeToken(ctx, App{in.App.ClientID, NewSecret(in.App.ClientSecret)})
		if e := checked(t, err, ErrRefused); e.Code != "unauthorized_client" {
			t.Errorf("got %+v", e)
		}
		must(client.Me(ctx))(t)
		for range 2 { // It is no error if it is revoked already.
			if err := client.RevokeToken(ctx, app); err != nil {
				t.Error(err)
			}
		}
		_, err = client.Me(ctx)
		checkError(t, err, ErrTokenRefused)
	})
}

// checkReadScopes makes every call that reads, except those that need no
// token.
func checkReadScopes(t *testing.T, c *Client, userID string) {
	t.Helper()
	ctx := t.Context()
	errs := map[string]error{}
	home, err := c.HomeTimeline(ctx, Paging{})
	errs["home"] = err
	if len(home.Items) == 0 {
		t.Fatalf("the home timeline is empty: %v", err)
	}
	id := home.Items[0].ID
	_, errs["public"] = c.PublicTimeline(ctx, false, Paging{})
	_, errs["status"] = c.Status(ctx, id)
	_, errs["statuses"] = c.Statuses(ctx, []string{id})
	_, errs["context"] = c.Context(ctx, id)
	_, errs["account"] = c.Account(ctx, userID)
	_, errs["lookup"] = c.LookupAccount(ctx, "bob")
	_, errs["resolve"] = c.ResolveAccount(ctx, "bob")
	_, errs["relationships"] = c.Relationships(ctx, []string{userID})
	_, errs["posts"] = c.AccountStatuses(ctx, userID, true, Paging{})
	_, errs["followers"] = c.Followers(ctx, userID, "", 0)
	_, errs["following"] = c.Following(ctx, userID, "", 0)
	_, errs["emojis"] = c.Emojis(ctx, func(Emoji) {})
	for name, err := range errs {
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMastodonTimelines(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		alice := instanceClient(t, in, NewSecret(in.Users[0].Token))

		// The server's jobs put posts into home timelines a little later.
		var all Page[Status]
		for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
			all = must(alice.HomeTimeline(ctx, Paging{Limit: 40}))(t)
			if len(all.Items) >= 8 || time.Now().After(deadline) {
				break
			}
		}
		n := len(all.Items)
		if n < 8 || all.Dropped > 0 || all.Preparing || all.Newer != all.Items[0].ID {
			t.Fatalf("got %d posts, %+v", n, all)
		}

		// Older ones, by the cursors of the server.
		var ids []string
		for p := (Paging{Limit: 3}); ; {
			page := must(alice.HomeTimeline(ctx, p))(t)
			for _, s := range page.Items {
				ids = append(ids, s.ID)
			}
			if page.Older == "" || len(ids) > n {
				break
			}
			p.Before = page.Older
		}
		if !slices.EqualFunc(all.Items, ids, func(s Status, id string) bool { return s.ID == id }) {
			t.Errorf("paging gave %d posts of %d: %v", len(ids), n, ids)
		}
		// Those that directly follow one, and not the newest.
		after := must(alice.HomeTimeline(ctx, Paging{After: ids[n-1], Limit: 2}))(t)
		if len(after.Items) != 2 || after.Items[0].ID != ids[n-3] || after.Items[1].ID != ids[n-2] {
			t.Errorf("after the oldest: got %+v", after)
		}
		if none := must(alice.HomeTimeline(ctx, Paging{After: ids[0]}))(t); len(none.Items) > 0 || none.Newer != "" {
			t.Errorf("after the newest: got %+v", none)
		}

		public := must(instanceClient(t, in, Secret{}).PublicTimeline(ctx, true, Paging{Limit: 40}))(t)
		if len(public.Items) < 4 {
			t.Errorf("got %d public posts", len(public.Items))
		}
		for _, s := range public.Items {
			if s.Visibility != VisibilityPublic || s.Reblog != nil || s.InReplyToID != "" {
				t.Errorf("in the public timeline: %+v", s)
			}
		}
	})
}

func TestMastodonPosts(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		alice, bob := in.Users[0], in.Users[1]
		client, bobs := instanceClient(t, in, NewSecret(alice.Token)), instanceClient(t, in, NewSecret(bob.Token))
		posts := append(must(client.AccountStatuses(ctx, alice.ID, true, Paging{}))(t).Items,
			must(client.AccountStatuses(ctx, bob.ID, true, Paging{}))(t).Items...)
		find := func(text string) Status {
			t.Helper()
			for _, s := range posts {
				if strings.Contains(s.ContentHTML, text) && s.Reblog == nil {
					return s
				}
			}
			t.Fatalf("no post has %q", text)
			return Status{}
		}

		hello := find("Hello from alice!")
		if hello.FavouritesCount != 1 || hello.ReblogsCount != 1 || hello.Favourited || hello.Reblogged || hello.QuoteApproval == nil {
			t.Errorf("got %+v", hello)
		}
		if seen := must(bobs.Status(ctx, hello.ID))(t); !seen.Favourited || !seen.Reblogged || seen.QuoteApproval.CurrentUser != "automatic" {
			t.Errorf("bob sees %+v", seen)
		}
		boost := slices.IndexFunc(posts, func(s Status) bool { return s.Reblog != nil })
		if boost < 0 || posts[boost].Reblog.ID != hello.ID || posts[boost].Account.ID != bob.ID {
			t.Errorf("no boost of the post")
		}
		if s := find("A tag and a link:"); len(s.Tags) != 1 || s.Tags[0].Name != "mikao" || !strings.Contains(s.ContentHTML, "example.com") {
			t.Errorf("got %+v", s)
		}
		if s := find("behind a content warning"); s.SpoilerText != "Sample warning" || !s.Sensitive {
			t.Errorf("got %+v", s)
		}
		if s := find("Which one?"); s.Poll == nil || len(s.Poll.Options) != 2 || s.Poll.ExpiresAt == nil || !s.Poll.Voted || len(s.Poll.OwnVotes) > 0 {
			t.Errorf("got %+v", s)
		}
		if s := find("A quote of what"); s.Quote == nil || s.Quote.State != "accepted" || s.Quote.Status == nil || s.Quote.Status.ID != hello.ID {
			t.Errorf("got %+v", s.Quote)
		}
		reply := find("a reply to you.")
		if reply.InReplyToID != hello.ID || reply.InReplyToAccountID != alice.ID || len(reply.Mentions) != 1 || reply.Mentions[0].Acct != "alice" {
			t.Errorf("got %+v", reply)
		}

		thread := must(client.Context(ctx, hello.ID))(t)
		if len(thread.Ancestors) != 0 || !slices.ContainsFunc(thread.Descendants, func(s Status) bool { return s.ID == reply.ID }) {
			t.Errorf("got %+v", thread)
		}
		if up := must(client.Context(ctx, reply.ID))(t); len(up.Ancestors) != 1 || up.Ancestors[0].ID != hello.ID {
			t.Errorf("got %+v", up)
		}
		if both := must(client.Statuses(ctx, []string{hello.ID, reply.ID, "1"}))(t); len(both) != 2 {
			t.Errorf("got %d posts", len(both))
		}

		direct, private := find("only you can read this."), find("Only followers can read this.")
		if direct.Visibility != VisibilityDirect || private.Visibility != VisibilityPrivate {
			t.Errorf("got %s and %s", direct.Visibility, private.Visibility)
		}
		anonymous := instanceClient(t, in, Secret{})
		for _, id := range []string{direct.ID, private.ID, "1"} {
			_, err := anonymous.Status(ctx, id)
			checkError(t, err, ErrNotFound)
			_, err = anonymous.Context(ctx, id)
			checkError(t, err, ErrNotFound)
		}
	})
}

func TestMastodonUsers(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		alice, bob := in.Users[0], in.Users[1]
		client := instanceClient(t, in, NewSecret(alice.Token))

		// The domain of the accounts is good too, also if it is not that of
		// the pages.
		for _, name := range []string{"bob", "BOB", "bob@" + in.AccountDomain} {
			if a := must(client.LookupAccount(ctx, name))(t); a.ID != bob.ID || a.Acct != "bob" || !strings.HasPrefix(a.URL, in.URL+"/") {
				t.Errorf("%s: got %+v", name, a)
			}
		}
		_, err := client.LookupAccount(ctx, "nobody")
		checkError(t, err, ErrNotFound)
		_, err = client.ResolveAccount(ctx, "nobody")
		checkError(t, err, ErrNotFound)
		_, err = client.Account(ctx, "1")
		checkError(t, err, ErrNotFound)
		if a := must(client.Account(ctx, bob.ID))(t); a.Username != "bob" || a.CreatedAt.IsZero() || a.FollowersCount < 1 {
			t.Errorf("got %+v", a)
		}
		relations := must(client.Relationships(ctx, []string{bob.ID, "1"}))(t)
		if len(relations) != 1 || relations[0].ID != bob.ID || !relations[0].Following || !relations[0].FollowedBy || relations[0].Muting {
			t.Errorf("got %+v", relations)
		}

		followers := must(client.Followers(ctx, bob.ID, "", 1))(t)
		if len(followers.Items) != 1 || followers.Items[0].ID != alice.ID || followers.Older == "" || followers.Older == alice.ID {
			t.Errorf("got %+v", followers)
		}
		if rest := must(client.Followers(ctx, bob.ID, followers.Older, 1))(t); len(rest.Items) != 0 || rest.Older != "" {
			t.Errorf("after the last one: got %+v", rest)
		}
		if following := must(client.Following(ctx, bob.ID, "", 0))(t); len(following.Items) != 1 || following.Items[0].ID != alice.ID {
			t.Errorf("got %+v", following)
		}

		for _, s := range must(client.AccountStatuses(ctx, bob.ID, false, Paging{}))(t).Items {
			if s.InReplyToID != "" {
				t.Errorf("a reply shows: %+v", s)
			}
		}
	})
}

func TestMastodonServerIsVerified(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		// Without the certificate of its authority nothing is sent. The name
		// is one that the certificate is not for.
		_, port, _ := strings.Cut(strings.TrimPrefix(in.URL, "https://"), ":")
		guard := must(netguard.New("proxy:" + port))(t)
		origin := must(guard.Parse("https://proxy:" + port))(t)
		_, err := New(guard, origin, NewSecret(secret)).Me(t.Context())
		checkError(t, err, ErrUnavailable)
		if errors.Is(err, netguard.ErrNotFound) {
			t.Error("the name was not found")
		}
	})
}
