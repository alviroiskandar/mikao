package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/service"
)

// notes is what a command prints while it runs.
type notes struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (n *notes) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text.Write(p)
}

func (n *notes) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.text.String()
}

var pageLine = regexp.MustCompile(`(?m)^  (http\S+)$`)

// approving runs a command that shows a page on which to approve mikao, and
// answers it with the code that approve gets there.
func approving(t *testing.T, code int, approve func(page string) string, args ...string) (out, errOut string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	in, typed := io.Pipe()
	var o, e notes
	done := make(chan int, 1)
	go func() { done <- run(ctx, args, in, &o, &e) }()
	for {
		if page := pageLine.FindStringSubmatch(e.String()); page != nil {
			_, _ = io.WriteString(typed, approve(page[1])+"\n")
			_ = typed.Close()
			break
		}
		select {
		case got := <-done:
			t.Fatalf("%q: ended with %d before it showed a page: %s", args, got, e.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if got := <-done; got != code {
		t.Fatalf("%q: exit code %d, want %d\n%s%s", args, got, code, o.String(), e.String())
	}
	return o.String(), e.String()
}

func TestAccountOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	var seen strings.Builder
	look := func(when string) {
		t.Helper()
		text := seen.String() + c.dump()
		if len(server.Secrets()) < 4 {
			t.Errorf("%s, there are only %d secrets", when, len(server.Secrets()))
		}
		for _, one := range server.Secrets() {
			for _, form := range forms(one) {
				if strings.Contains(text, form) {
					t.Errorf("%s, %s shows as %s in:\n%s", when, one, form, text)
				}
			}
		}
	}
	approve := func(page string) string { return server.Approve(t, "ali", page).Get("code") }

	out, errOut := approving(t, exitOK, approve, "account", "add", server.URL, "--owner", "alice", "--json")
	seen.WriteString(out + errOut)
	if !strings.Contains(errOut, "as far as Mastodon has it") {
		t.Errorf("got %q", errOut)
	}
	made := decode[api.Connection](t, out)
	if made.Account != "ali@"+server.Host || made.Software != service.SoftwareMastodon || made.Owner.Name != "alice" {
		t.Errorf("got %+v", made)
	}
	look("connected")
	out, errOut = approving(t, exitRefused, func(string) string { return "wrong" }, "account", "add", server.URL, "--owner", "alice")
	seen.WriteString(out + errOut)
	out, errOut = approving(t, exitRefused, approve, "account", "add", server.URL, "--owner", "alice")
	seen.WriteString(out + errOut)
	if len(server.Tokens()) != 1 {
		t.Errorf("valid are %v", server.Tokens())
	}

	server.Revoke(server.Tokens()[0])
	out, errOut = approving(t, exitOK, approve, "account", "set-key", made.Account, "--json")
	seen.WriteString(out + errOut)
	if got := decode[accountOutput](t, out); got.State != service.StateActive || !*got.OldKeyRevoked {
		t.Errorf("got %+v", got)
	}
	run := func(code int, args ...string) string {
		t.Helper()
		out, errOut := c.run(code, "", args...)
		seen.WriteString(out + errOut)
		return out
	}
	run(exitOK, "account", "check", made.Account)
	run(exitOK, "key", "add")
	if out := run(exitOK, "key", "rotate"); !regexp.MustCompile(`current +1 +0 +1\n`).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	run(exitOK, "audit", "list", "--json")
	look("rotated")
	server.Fail("/oauth/revoke", 500)
	if out := run(exitOK, "account", "remove", made.Account, "--yes", "--json"); *decode[accountOutput](t, out).KeyRevoked {
		t.Errorf("got %s", out)
	}
	if !strings.Contains(seen.String(), "the settings of the server") {
		t.Error("nobody is told where to revoke the token")
	}
	look("removed")
}

func TestReadingOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	out, _ := approving(t, exitOK, func(page string) string { return server.Approve(t, "ali", page).Get("code") },
		"account", "add", server.URL, "--owner", "alice", "--json")
	account := decode[api.Connection](t, out).Account
	run := func(code int, args ...string) (string, string) {
		t.Helper()
		out, errOut := c.run(code, "", append(args, "--account", account)...)
		return regexp.MustCompile(`\d{4}-\d\d-\d\d \S+ \S\d\d:\d\d`).ReplaceAllString(out, "TIME"), errOut
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got\n%s\nwant\n%s", what, got, want)
		}
	}

	server.AddUsers(mastodontest.FakeUser{Acct: "bob", More: map[string]any{
		"display_name": "Bob", "note": "<p>Hi</p>", "statuses_count": 3,
		"fields": []any{map[string]any{"name": "Web", "value": `<a href="https://b.example/">b.example</a>`, "verified_at": "2026-12-01T00:00:00.000Z"}},
	}})
	first := server.AddStatuses(mastodontest.FakeStatus{
		ID: "101", By: "bob", HTML: "<p>One<br>two \x1b[31m <a href=\"https://evil.example/\">https://bank.example/</a></p><blockquote><p>three</p></blockquote>",
		More: map[string]any{"visibility": "unlisted", "edited_at": "2026-12-28T10:00:00.000Z", "reblogs_count": 1, "poll": map[string]any{
			"id": "1", "options": []any{map[string]any{"title": "yes", "votes_count": nil}},
		}},
	})[0]
	server.AddStatuses(
		mastodontest.FakeStatus{ID: "102", By: "eve", Boosts: first},
		mastodontest.FakeStatus{ID: "103", By: "eve", HTML: "look", Quotes: first, QuoteState: "pending"},
		mastodontest.FakeStatus{ID: "104", By: "bob", HTML: "secret", More: map[string]any{"filtered": mastodontest.Filtered("Spoilers", "warn", "home", "thread")}},
		mastodontest.FakeStatus{ID: "105", By: "bob", HTML: "secret", ReplyTo: first, More: map[string]any{"filtered": mastodontest.Filtered("No", "hide", "home", "thread")}},
		mastodontest.FakeStatus{ID: "106", By: "eve", HTML: "answer", ReplyTo: "105"},
	)
	const post = `Bob (@bob), TIME, quiet public, edited TIME
    ID: 101
    One
    two \u001b[31m https://bank.example/ (https://evil.example/)

    > three
    Choice 1: yes
    1 reply, 1 boost
`
	out, errOut := run(exitOK, "timeline", "home")
	want("home", out, `@eve, TIME, public
    ID: 106
    Replies to: 105 (your filter No covers it)
    answer

Bob (@bob), TIME, public
    ID: 104
    It matches your filter Spoilers.
    "mikao note show" shows the content.

@eve, TIME, public
    ID: 103
    look
    It quotes a post, which its author has not agreed to yet.

@eve, TIME, public
    ID: 102
    Boost of:
        `+strings.ReplaceAll(strings.TrimSuffix(strings.ReplaceAll(post, "\n", "\n        "), "        "), "\n        \n", "\n\n")+`
`+post)
	if !strings.Contains(errOut, "--after 101") || strings.Contains(errOut, "newest posts") {
		t.Errorf("got the hint %q", errOut)
	}
	if _, errOut = run(exitOK, "timeline", "home", "--after", "101"); !strings.Contains(errOut, "keeps only the newest posts") {
		t.Errorf("got the hint %q", errOut)
	}
	server.SetPreparing(true)
	if _, errOut = run(exitOK, "timeline", "home"); !strings.Contains(errOut, "Look again in a minute") {
		t.Errorf("got the hint %q", errOut)
	}
	if _, errOut = run(exitOK, "timeline", "home", "--json"); errOut != "" {
		t.Errorf("with --json, got the hint %q", errOut)
	}
	out, _ = run(exitOK, "note", "show", first)
	want("the thread", out, post+`
Replies:
    Your filter No hides this post.
        ID: 105

        @eve, TIME, public
            ID: 106
            Replies to: 105
            answer
`)
	server.SetTooLong(true)
	if _, errOut = run(exitOK, "note", "show", first); !strings.Contains(errOut, "too long") {
		t.Errorf("got the hint %q", errOut)
	}
	out, _ = run(exitOK, "profile", "show", "bob")
	for _, line := range []string{"    Posts: 3\n", "    On other servers: @bob@accounts.example\n", "    Description:\n        Hi\n", "says the server:\n        Web\n        https://b.example/\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("the profile lacks %q:\n%s", line, out)
		}
	}
	run(exitRefused, "timeline", "social")
	run(exitRefused, "timeline", "social", "--follow")
}

func TestFollowOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	server.SetStreaming(true)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	out, _ := approving(t, exitOK, func(page string) string { return server.Approve(t, "ali", page).Get("code") },
		"account", "add", server.URL, "--owner", "alice", "--json")
	account := decode[api.Connection](t, out).Account
	server.Calls()
	home := c.begin("timeline", "home", "--account", account)
	notifications := c.begin("notifications", "--account", account, "--json")
	looked := map[string]int{}
	c.wait("both know what was there before", func() bool {
		for _, call := range server.Calls() {
			looked[call]++
		}
		return looked["/api/v1/timelines/home"] >= 2 && looked["/api/v1/notifications"] >= 2
	})
	post := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "<p>Hello</p>"})[0]
	server.TellStatus("user", "update", post)
	heard := server.Notify(mastodontest.FakeNotification{Type: "favourite", By: "bob", Status: post})[0]
	server.TellNotification(heard)
	c.wait("a post", func() bool { return strings.Contains(home.out.String(), post) })
	c.wait("a notification", func() bool { return strings.HasSuffix(notifications.out.String(), "}\n") })
	if n := decode[api.Notification](t, notifications.out.String()); n.ID != heard || !strings.Contains(home.errOut.String(), "Waiting for new posts.") {
		t.Errorf("got %+v and %s", n, home.errOut.String())
	}
	home.interrupt()
	home.wantEnd(exitOK)
	server.Revoke(server.Tokens()[0])
	notifications.wantEnd(exitRefused)
}

func TestWritingOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	approving(t, exitOK, func(page string) string { return server.Approve(t, "ali", page).Get("code") },
		"account", "add", server.URL, "--owner", "alice")
	run := func(code int, args ...string) (string, string) {
		t.Helper()
		return c.run(code, "", append(args, "--account", "ali@"+server.Host)...)
	}
	// made checks the last post, and returns it.
	made := func(what string, want map[string]any) mastodontest.FakePost {
		t.Helper()
		posted := server.Posted()
		last := posted[len(posted)-1]
		for name, value := range want {
			if got := last.Params[name]; !reflect.DeepEqual(got, value) {
				t.Errorf("%s: %s is %v, want %v", what, name, got, value)
			}
		}
		return last
	}
	has := func(what, got string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(got, part) {
				t.Errorf("%s: %q is missing in\n%s", what, part, got)
			}
		}
	}
	server.AddUsers(mastodontest.FakeUser{Acct: "bob"}, mastodontest.FakeUser{Acct: "eve@far.example"})
	picture := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(picture, []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}

	// What the account has set counts, unless the command says something else.
	server.SetPreferences("private", true, "id")
	out, _ := run(exitOK, "note", "post", "one")
	has("a post", out, "Posted as ", ", followers\n")
	made("a post", map[string]any{"visibility": "private", "language": "id", "sensitive": false})
	run(exitOK, "note", "post", "two", "--visibility", "home", "--file", picture)
	made("a file", map[string]any{"visibility": "unlisted", "sensitive": true})
	run(exitOK, "note", "post", "three", "--file", picture, "--sensitive=false")
	made("a file", map[string]any{"visibility": "private", "sensitive": false})
	server.SetPreferences("public", false, "en")
	run(exitOK, "note", "post", "four", "--file", picture, "--sensitive")
	made("a file", map[string]any{"visibility": "public", "sensitive": true})

	theirs := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "<p>@eve hi</p>", More: map[string]any{
		"visibility": "unlisted", "mentions": []any{map[string]any{"id": "u-eve", "username": "eve", "acct": "eve@far.example"}},
	}})[0]
	_, errOut := run(exitUsage, "note", "reply", theirs, "x", "--visibility", "public")
	has("a wider reply", errOut, "must be one of")
	_, errOut = run(exitUsage, "note", "post", "hello @bob", "--visibility", "specified", "--to", "@eve@far.example")
	has("somebody else is named", errOut, "names @bob")
	_, errOut = run(exitNotFound, "note", "delete", "999", "--yes")
	has("no such post", errOut, "ali@"+server.Host+": ")
	if got := len(server.Posted()); got != 4 {
		t.Errorf("there are %d posts", got)
	}

	out, _ = run(exitOK, "note", "renote", theirs)
	has("a boost", out, "Boosted as ", "Boost of:")
	out, _ = run(exitOK, "note", "react", theirs)
	has("a favourite", out, "Favourited as ")
	_, errOut = run(exitUsage, "note", "react", theirs, "\U0001f44d")
	has("another reaction", errOut, "which is a favourite")
	out, _ = run(exitOK, "note", "unreact", theirs)
	has("no favourite", out, "Took back the favourite as ")

	asked := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "Which?", More: map[string]any{"poll": map[string]any{
		"id": "9", "multiple": true, "options": []any{map[string]any{"title": "a"}, map[string]any{"title": "b"}, map[string]any{"title": "c"}},
	}}})[0]
	server.Calls()
	run(exitOK, "note", "vote", asked, "1", "3")
	if calls := server.Calls(); !slices.Contains(calls, "POST /api/v1/polls/9/votes") {
		t.Errorf("the server was asked %v", calls)
	}

	_, errOut = run(exitUsage, "schedule", "post", "later", "--file", picture, "--at", time.Now().Add(25*time.Hour).Format(time.RFC3339))
	has("too late for a file", errOut, "a day after its upload", "1 file was uploaded, and the server deletes")
	out, _ = run(exitOK, "schedule", "post", "later", "--visibility", "specified", "--to", "@bob", "--at", time.Now().Add(time.Hour).Format(time.RFC3339))
	has("a scheduled one", out, "Visibility: private mention\n", "To: @bob\n", "Language: en\n")
}

// A reply tells nobody of itself whom it does not name.
func TestReplyingOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	approving(t, exitOK, func(page string) string { return server.Approve(t, "ali", page).Get("code") },
		"account", "add", server.URL, "--owner", "alice")
	run := func(args ...string) string {
		t.Helper()
		out, _ := c.run(exitOK, "", append(args, "--account", "ali@"+server.Host)...)
		return out
	}
	server.AddUsers(mastodontest.FakeUser{Acct: "bob"})
	theirs := server.AddStatuses(mastodontest.FakeStatus{By: "bob", HTML: "<p>hi</p>", More: map[string]any{"visibility": "public"}})[0]
	server.SetPreferences("unlisted", false, "en")
	run("note", "reply", theirs, "hello")
	if posted := server.Posted(); len(posted) != 1 || posted[0].Params["status"] != "@bob hello" || posted[0].Params["visibility"] != "unlisted" {
		t.Errorf("got %+v", posted)
	}
	planned := decode[api.ScheduledPost](t, run("schedule", "reply", theirs, "later", "--at", time.Now().Add(time.Hour).Format(time.RFC3339), "--json"))
	if len(planned.Recipients) != 1 {
		t.Errorf("got %+v", planned)
	}
	planned = decode[api.ScheduledPost](t, run("schedule", "edit", planned.ID, "changed", "--json"))
	if len(planned.Recipients) != 1 || planned.Post.Text != "changed" || planned.Post.Language != "en" {
		t.Errorf("after a change: got %+v", planned)
	}
}

// Notifications, following and requests to follow.
func TestFollowingOnMastodon(t *testing.T) {
	c := newCLI(t)
	server := mastodontest.NewFake(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", server.Host)
	c.add("alice", authz.User)
	server.SetAccount("ali", mastodontest.FakeAccount{ID: "1", Username: "ali"})
	approve := func(page string) string { return server.Approve(t, "ali", page).Get("code") }
	account := "ali@" + server.Host
	approving(t, exitOK, approve, "account", "add", server.URL, "--owner", "alice")
	run := func(code int, args ...string) (out, errOut string) {
		t.Helper()
		return c.run(code, "", append(args, "--account", account)...)
	}
	want := func(what, got string, parts ...string) {
		t.Helper()
		for _, part := range parts {
			if !strings.Contains(got, part) {
				t.Errorf("%s: %q is missing in\n%s", what, part, got)
			}
		}
	}

	server.AddUsers(
		mastodontest.FakeUser{Acct: "bob", More: map[string]any{"locked": true}},
		mastodontest.FakeUser{Acct: "eve@bad.example", Relation: map[string]any{"domain_blocking": true}},
	)
	post := server.AddStatuses(mastodontest.FakeStatus{By: "ali", HTML: "<p>mine</p>"})[0]
	ids := server.Notify(
		mastodontest.FakeNotification{Type: "moderation_warning", By: "ali", More: map[string]any{
			"moderation_warning": map[string]any{"id": "3", "action": "mark_statuses_as_sensitive", "text": "Stop\x1b[2J"}}},
		mastodontest.FakeNotification{Type: "status", By: "bob"},
		mastodontest.FakeNotification{Type: "reblog", By: "bob", Status: post},
		mastodontest.FakeNotification{Type: "favourite", By: "bob", Status: post},
	)
	server.HoldBack(1, 3)
	out, errOut := run(exitOK, "notifications")
	want("notifications", out, "@bob favourited a post\n", "@bob boosted a post\n", "@bob posted\n", "ID: "+ids[3]+"\n", "mine",
		"warned the account: mark statuses as sensitive\n", "Stop\\u001b[2J", "/disputes/strikes/3\n")
	want("beside them", errOut, "Unread: 4\n", "not listed: 3, from 1 users", server.URL+"/notifications/requests")
	run(exitRefused, "notifications", "mark-read", "--seen", ids[2])
	run(exitOK, "notifications", "mark-read", "--seen", ids[3])
	out, _ = run(exitOK, "notifications", "--json")
	if page := decode[api.NotificationPage](t, out); *page.Unread != 0 || *page.HeldBack.Users != 1 || page.Items[1].MisskeyType != "reblog" {
		t.Errorf("got %s", out)
	}
	server.HoldBackOthers()
	_, errOut = run(exitOK, "notifications")
	want("other kinds", errOut, "from 1 users", "also holds back other kinds")
	server.Fail("/api/v2/notifications/policy", 500)
	_, errOut = run(exitOK, "notifications")
	want("nobody knows what is held back", errOut, "did not say whether it holds some back")

	out, _ = run(exitOK, "follow", "bob")
	want("follow", out, "has asked to follow bob, who has not answered yet")
	out, _ = run(exitOK, "unfollow", "bob", "--yes")
	want("unfollow", out, "does not follow bob.")
	_, errOut = run(exitRefused, "follow", "eve@bad.example")
	want("a blocked server", errOut, "blocks the server of the user")
	out, _ = run(exitOK, "profile", "show", "eve@bad.example")
	want("the profile", out, "on a server that the account blocks")
	server.AskToFollow("bob")
	out, _ = run(exitOK, "follow-requests", "list")
	want("requests", out, "@bob")
	run(exitOK, "follow-requests", "accept", "bob")
	run(exitNotFound, "follow-requests", "reject", "bob")

	// A connection of before.
	server.Narrow(server.Tokens()[0], strings.Fields("read:accounts read:follows read:search read:statuses")...)
	for _, query := range []string{"UPDATE connections SET permissions_granted = '{read:account}'", "UPDATE oauth_apps SET scopes = 'old'"} {
		if _, err := c.pool.Exec(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	server.Calls()
	for _, args := range [][]string{{"notifications"}, {"notifications", "mark-read"}, {"follow", "bob"}, {"follow-requests", "accept", "bob"}} {
		_, errOut = run(exitRefused, args...)
		want(args[0], errOut, "has to be approved again", "mikao account set-key")
	}
	if calls := server.Calls(); slices.ContainsFunc(calls, func(call string) bool { return !strings.HasPrefix(call, "/api/v1/accounts/") }) {
		t.Errorf("the server was asked %v", calls)
	}
	out, _ = c.run(exitOK, "", "account", "show", account)
	want("the connection", out, "read:notifications write:notifications write:following", "mikao account set-key")
	approving(t, exitOK, approve, "account", "set-key", account)
	out, _ = c.run(exitOK, "", "account", "show", account)
	if strings.Contains(out, "Lacks") {
		t.Errorf("got\n%s", out)
	}
	run(exitOK, "notifications")
}
