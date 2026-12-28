package main

import (
	"bytes"
	"context"
	"io"
	"regexp"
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

func allowMastodon(t *testing.T) {
	t.Helper()
	before := moreOptions
	moreOptions = []service.Option{service.WithMastodon()}
	t.Cleanup(func() { moreOptions = before })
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

	if moreOptions == nil {
		// Nothing but another build of mikao allows it.
		_, errOut := c.run(exitFailure, "", "account", "add", server.URL, "--owner", "alice")
		if calls := server.Calls(); len(calls) != 1 || calls[0] != "/api/meta" {
			t.Errorf("the server was asked %v: %s", calls, errOut)
		}
	}

	allowMastodon(t)
	out, errOut := approving(t, exitOK, approve, "account", "add", server.URL, "--owner", "alice", "--json")
	seen.WriteString(out + errOut)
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
	allowMastodon(t)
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
	run(exitRefused, "timeline", "local", "--follow")
	run(exitRefused, "timeline", "social")

	// What is not possible yet, in one sentence and without asking.
	server.Calls()
	for _, args := range [][]string{
		{"note", "post", "x"}, {"note", "reply", first, "x"}, {"note", "quote", first, "x"}, {"note", "renote", first}, {"note", "delete", first, "--yes"},
		{"note", "react", first, "\u2764"}, {"note", "unreact", first}, {"note", "vote", first, "1"}, {"follow", "bob"}, {"unfollow", "bob", "--yes"},
		{"follow-requests", "list"}, {"follow-requests", "accept", "bob"}, {"follow-requests", "reject", "bob"},
		{"notifications"}, {"notifications", "mark-read"}, {"notifications", "--follow"},
		{"schedule", "list"}, {"schedule", "post", "x", "--at", time.Now().Add(time.Hour).Format(time.RFC3339)},
	} {
		out, errOut := c.run(exitRefused, "x", append(args, "--account", account)...)
		if out != "" || !strings.Contains(errOut, "mikao can only read with accounts on this server so far") {
			t.Errorf("%q: got %q and %q", args, out, errOut)
		}
	}
	if calls := server.Calls(); len(calls) > 0 {
		t.Errorf("the server was asked %v", calls)
	}
}
