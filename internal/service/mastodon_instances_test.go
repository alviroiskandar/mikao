//go:build mastodon

package service_test

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// Mastodon allows few logins, so one test does all there is to do.
func TestMastodonAccounts(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		f := newConnected(t)
		host := strings.TrimPrefix(in.URL, "https://")
		guard, err := netguard.New(host)
		must(t, err)
		f.Service = service.New(f.pool, password.New(cheap, 1), service.WithMisskey(guard, secret.NewKeyring(f.keyFile)))
		alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)

		approveAs := func(username, page string) url.Values {
			t.Helper()
			to, err := in.Approve(t.Context(), username, page)
			must(t, err)
			return to.Query()
		}
		approve := func(page string, err error) url.Values {
			t.Helper()
			must(t, err)
			return approveAs("alice", page)
		}
		connect := func(user service.User) (service.Revocation, error) {
			t.Helper()
			page, err := f.BeginMiAuth(t.Context(), service.AsUser(user.ID), in.URL, callback)
			return f.CompleteOAuth(t.Context(), service.AsUser(user.ID), back(approve(page, err)))
		}
		check := func(what string, user service.User, c service.Connection, want service.ConnectionState) {
			t.Helper()
			got, err := f.CheckConnection(t.Context(), service.AsUser(user.ID), c.ID)
			if err != nil || got.State != want {
				t.Errorf("%s: got %+v, %v", what, got, err)
			}
		}

		alices, err := connect(alice)
		must(t, err)
		if c := alices.Connection; c.Address() != "alice@"+host || c.RemoteID != in.Users[0].ID || len(c.Permissions.Granted) == 0 || len(c.Permissions.Missing) > 0 {
			t.Errorf("got %+v", c)
		}
		// Once more: the server gives the same token, which must stay valid.
		_, err = connect(alice)
		wantError(t, "again", err, service.ErrAlreadyConnected)
		check("after a second approval", alice, alices.Connection, service.StateActive)

		// Two users of mikao with the same account do not share a token.
		bobs, err := connect(bob)
		must(t, err)
		removed, err := f.RemoveConnection(t.Context(), service.AsUser(alice.ID), alices.Connection.ID)
		if err != nil || removed.Err != nil {
			t.Errorf("got %+v, %v", removed, err)
		}
		check("after another user has gone", bob, bobs.Connection, service.StateActive)

		checkReading(t, f, in, bob, bobs.Connection)

		// Another token, by a code that the server shows.
		byCode, err := f.BeginByCodeAgain(t.Context(), commandLine, bobs.Connection.ID)
		code := approve(byCode.URL, err).Get("code")
		replaced, err := f.CompleteByCode(t.Context(), commandLine, byCode, config.NewSecret(code))
		if err != nil || replaced.Err != nil {
			t.Errorf("got %+v, %v", replaced, err)
		}
		check("with another token", bob, bobs.Connection, service.StateActive)

		carols := connectBefore(t, f, in, bob, "carol")
		checkBefore(t, f, in, bob, carols)
		byCode, err = f.BeginByCodeAgain(t.Context(), commandLine, carols.c.ID)
		must(t, err)
		code = approveAs("carol", byCode.URL).Get("code")
		replaced, err = f.CompleteByCode(t.Context(), commandLine, byCode, config.NewSecret(code))
		must(t, err)
		if c := replaced.Connection; replaced.Err != nil || c.ID != carols.c.ID || len(c.Lacks()) > 0 {
			t.Errorf("approved again: got %+v", replaced)
		}
		if err := in.Call(t.Context(), carols.token, "GET", "/api/v1/accounts/verify_credentials", nil, nil); err == nil {
			t.Error("the old token is still valid")
		}
		people := &acting{t, f, in, service.AsUser(bob.ID), carols.c, in.Users[2], in.Users[3]}
		people.checkFollowing()
		people.checkRequests()
		people.checkNotifications()

		results, err := f.DeleteUser(t.Context(), commandLine, bob.ID)
		if err != nil || len(results) != 2 || results[0].Err != nil || results[1].Err != nil {
			t.Errorf("got %+v, %v", results, err)
		}
	})
}

// checkReading reads with alice's account on an instance, all that mikao can
// read. Two instances know nothing of each other, so there are no users of
// other servers.
func checkReading(t *testing.T, f *connected, in *mastodontest.Instance, owner service.User, c service.Connection) {
	t.Helper()
	ctx, as := t.Context(), service.AsUser(owner.ID)
	timeline := func(name service.TimelineName, r service.NotesRequest) api.NotePage {
		t.Helper()
		page, err := f.ReadTimeline(ctx, as, c.ID, name, r)
		must(t, err)
		return api.NewNotePage(page)
	}
	home := timeline(service.TimelineHome, service.NotesRequest{Limit: 40})
	find := func(text string) api.Note {
		t.Helper()
		for _, n := range home.Items {
			if strings.Contains(n.Text, text) {
				return n
			}
		}
		t.Fatalf("no post has %q", text)
		return api.Note{}
	}
	// Its administrators would have to approve hashtags first.
	if tags, err := f.PopularHashtags(ctx, as, c.ID); err != nil || len(tags) != 0 {
		t.Errorf("popular hashtags: got %v, %v", tags, err)
	}
	hello := find("Hello from alice!")
	if hello.Author.Host != "" || hello.Author.Username != "alice" || hello.RenotesCount != 1 || len(hello.Reactions) != 1 || len(hello.Content) == 0 {
		t.Errorf("got %+v", hello)
	}
	if n := find("A tag and a link:"); !strings.Contains(asText(n.Content), `{"kind":"tag","text":"mikao"}`) ||
		!strings.Contains(asText(n.Content), `{"kind":"link","url":"https://example.com/a/long/path/to/a/page"}`) {
		t.Errorf("got %s", asText(n.Content))
	}
	if n := find("A quote of what"); n.Renote == nil || n.Renote.ID != hello.ID || n.QuoteState != "" || strings.Contains(n.Text, "RE:") {
		t.Errorf("the quote: got %s", asText(n))
	}
	if n := find("a reply to you."); n.Reply == nil || n.Reply.Note == nil || n.Reply.ID != hello.ID ||
		!strings.Contains(asText(n.Content), `{"kind":"mention","id":"`+hello.Author.ID+`","username":"alice"}`) {
		t.Errorf("the reply: got %s", asText(n))
	}
	if n := find("only you can read this."); n.Visibility != misskey.VisibilitySpecified {
		t.Errorf("got %s", n.Visibility)
	}
	if n := find("Which one?"); n.Poll == nil || len(n.Poll.Choices) != 2 || n.Poll.ExpiresAt == nil {
		t.Errorf("the poll: got %s", asText(n.Poll))
	}

	// Filters, with the token that mikao itself has.
	if n := find(mastodontest.CoveredText); n.Filtered == nil || n.Filtered.Hidden || n.Filtered.By[0] != "Sample cover" {
		t.Errorf("got %s", asText(n.Filtered))
	}
	if strings.Contains(asText(home), mastodontest.HiddenText) {
		t.Error("a hidden post shows")
	}
	top := find(mastodontest.SampleThread)
	if len(top.Files) != 1 || top.CW == nil {
		t.Fatalf("got %s", asText(top))
	}
	if file := top.Files[0]; file.Type != "image/png" || !file.Sensitive || file.Width != 640 || file.Description != "A sample picture" ||
		!strings.HasPrefix(file.URL, "https://") || file.ThumbnailURL == "" {
		t.Errorf("the picture: got %+v", file)
	}
	found, err := f.ReadThread(ctx, as, c.ID, top.ID, "")
	must(t, err)
	if replies := api.NewThread(found).Replies.Items; len(replies) != 2 || replies[1].Note.Filtered == nil || strings.Contains(asText(replies), mastodontest.HiddenText) {
		t.Errorf("the replies: got %s", asText(replies))
	}

	// Paging in both directions, one by one.
	last, before := home.Items[len(home.Items)-1], home.Items[len(home.Items)-2]
	if older := timeline(service.TimelineHome, service.NotesRequest{Limit: 1, Until: before.ID}); older.Items[0].ID != last.ID {
		t.Errorf("before %s: got %s", before.ID, older.Items[0].ID)
	}
	if newer := timeline(service.TimelineHome, service.NotesRequest{Limit: 1, Since: last.ID}); newer.Items[0].ID != before.ID {
		t.Errorf("after %s: got %s", last.ID, newer.Items[0].ID)
	}
	for _, name := range []service.TimelineName{service.TimelineLocal, service.TimelineGlobal} {
		if page := timeline(name, service.NotesRequest{}); len(page.Items) == 0 {
			t.Errorf("%s is empty", name)
		}
	}
	tagged, err := f.ReadHashtag(ctx, as, c.ID, "MIKAO", service.NotesRequest{})
	if must(t, err); len(tagged.Notes) == 0 || !slices.ContainsFunc(tagged.Notes, func(n misskey.Note) bool { return strings.Contains(asText(n), "A tag and a link:") }) {
		t.Errorf("the posts with a hashtag: got %s", asText(tagged))
	}

	user, err := f.ReadProfile(ctx, as, c.ID, service.UserName{Username: "bob"})
	must(t, err)
	p := api.NewProfile(user)
	address := ""
	if !strings.HasSuffix(in.URL, "//"+in.AccountDomain) {
		address = "bob@" + in.AccountDomain
	}
	if p.Acct != "bob" || !p.Relation.Following || p.FollowersCount == nil || p.Address != address {
		t.Errorf("got %s", asText(p))
	}
	ref := service.UserRef{ID: user.User.ID}
	followers, err := f.ReadFollows(ctx, as, c.ID, ref, service.ListFollowers, service.PageRequest{})
	if err != nil || len(followers.Items) != 1 || followers.Items[0].Username != "alice" || followers.Next != "" {
		t.Errorf("got %+v, %v", followers, err)
	}
	posts, err := f.ReadUserNotes(ctx, as, c.ID, ref, false, service.NotesRequest{Limit: 40})
	must(t, err)
	if len(posts.Notes) == 0 || slices.ContainsFunc(posts.Notes, func(n misskey.Note) bool { return n.ReplyID != "" && n.Reply != nil && n.Reply.User.ID != n.User.ID }) {
		t.Errorf("the posts of bob: got %d", len(posts.Notes))
	}
	if !slices.ContainsFunc(posts.Notes, func(n misskey.Note) bool { return n.IsPureRenote() && n.Renote != nil && n.Renote.ID == hello.ID }) {
		t.Error("the boost is missing")
	}
	_, err = f.ReadThread(ctx, as, c.ID, "1", "")
	wantError(t, "a post that does not exist", err, misskey.ErrNotFound)
}
