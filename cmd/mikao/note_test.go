package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/misskeytest"
)

func TestTimelineCommand(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.connect("bob", c.other, "bo")
	c.server.AddNotes(
		misskeytest.FakeNote{ID: "n1", By: "uma", Text: "first"},
		misskeytest.FakeNote{ID: "n2", By: "uma", Host: "remote.example", CW: "careful", Text: "secret"},
		// It tries to pass for two notes and to take over the terminal.
		misskeytest.FakeNote{ID: "n3", By: "uma", Text: "one\nroot (@root), now\n\x1b[31mred\u202e",
			Reactions: map[string]int{"👍": 2}},
	)
	account := connection.Account
	out, errOut := c.run(exitOK, "", "timeline", "home", "--account", account, "--limit", "2")
	want := `^The uma \(@uma\), \S+ \S+ \S+, public
    ID: n3
    one
    root \(@root\), now
    \\u001b\[31mred\\u202e
    👍 2

The uma \(@uma@remote\.example\), \S+ \S+ \S+, public
    ID: n2
    Content warning: careful
    "mikao note show" shows the content\.
$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	if !strings.Contains(errOut, "--after n2") {
		t.Errorf("got the hint %q", errOut)
	}

	read := func(args ...string) api.NotePage {
		t.Helper()
		out, errOut := c.run(exitOK, "", append([]string{"timeline", "local", "--account", account, "--json"}, args...)...)
		if errOut != "" {
			t.Errorf("got the hint %q", errOut)
		}
		return decode[api.NotePage](t, out)
	}
	if page := read("--after", "n2"); len(page.Items) != 1 || page.Items[0].ID != "n1" || *page.Next != "n1" {
		t.Errorf("got %+v", page)
	}
	if page := read("--since", "n1", "--limit", "1"); len(page.Items) != 1 || page.Items[0].ID != "n2" || *page.Newer != "n2" {
		t.Errorf("got %+v", page)
	}
	_, errOut = c.run(exitOK, "", "timeline", "home", "--account", account, "--since", "n1", "--limit", "1")
	if !strings.Contains(errOut, "--since n2") {
		t.Errorf("got the hint %q", errOut)
	}
	if out, errOut = c.run(exitOK, "", "timeline", "home", "--account", account, "--since", "n3"); out+errOut != "" {
		t.Errorf("nothing newer: got %q and %q", out, errOut)
	}
}

func TestNoteShow(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	poll := map[string]any{"multiple": false, "choices": []map[string]any{{"text": "yes", "votes": 1, "isVoted": true}}}
	files := []map[string]any{{"id": "f", "name": "a.png", "type": "image/png", "url": "https://media.example/a.png", "comment": "A sun", "isSensitive": true}}
	c.server.AddNotes(
		misskeytest.FakeNote{ID: "n0", By: "tom", Text: "gone"},
		misskeytest.FakeNote{ID: "n1", By: "uma", Text: "first\nline", ReplyID: "n0"},
		misskeytest.FakeNote{ID: "n2", By: "vic", CW: "careful", Text: "secret", ReplyID: "n1", More: map[string]any{"poll": poll, "files": files}},
		misskeytest.FakeNote{ID: "n3", By: "uma", Text: "reply", ReplyID: "n2"},
		misskeytest.FakeNote{ID: "n4", By: "vic", Text: "nested", ReplyID: "n3"},
		misskeytest.FakeNote{ID: "n5", By: "uma", Text: "quote", RenoteID: "n2"},
		misskeytest.FakeNote{ID: "n6", By: "uma", OnlyFor: "bo", Text: "private", ReplyID: "n2"},
	)
	c.server.DeleteNote("n0")
	out, errOut := c.run(exitOK, "", "note", "show", "n2", "--account", connection.Account)
	out = regexp.MustCompile(`, \d{4}-\S+ \S+ \S+, `).ReplaceAllString(out, ", TIME, ")
	const want = `The uma (@uma), TIME, public
    ID: n1
    Replies to: n0 (deleted)
    first
    line
    1 reply

The vic (@vic), TIME, public
    ID: n2
    Replies to: n1 by @uma: first ...
    Content warning: careful
    secret
    File: https://media.example/a.png (image/png, sensitive) A sun
    Choice 1: yes (1 vote), chosen
    2 replies, 1 renote

Replies:
    The uma (@uma), TIME, public
        ID: n3
        Replies to: n2 by @vic: careful
        reply
        1 reply

        The vic (@vic), TIME, public
            ID: n4
            Replies to: n3 by @uma: reply
            nested

    The uma (@uma), TIME, public
        ID: n5
        quote
        Renote of:
            The vic (@vic), TIME, public
                ID: n2
                Replies to: n1 by @uma: first ...
                Content warning: careful
                "mikao note show" shows the content.
                2 replies, 1 renote

    The uma (@uma), TIME, specified
        ID: n6
        Replies to: n2 by @vic: careful
        The author does not let this account see the note.
`
	if out != want || errOut != "" {
		t.Errorf("got\n%s%s", out, errOut)
	}
	out, _ = c.run(exitOK, "", "note", "show", "n2", "--account", connection.Account, "--after", "n3", "--json")
	if got := decode[api.Thread](t, out); got.Note.ID != "n2" || len(got.Ancestors) != 1 || len(got.Replies.Items) != 2 || got.Replies.Items[0].Note.ID != "n5" {
		t.Errorf("got %+v", got)
	}
}

func TestReadingNotesFails(t *testing.T) {
	c := newAccountCLI(t)
	connection, key := c.connect("alice", c.server, "ali")
	c.connect("bob", c.server, "ali")
	account := connection.Account
	fail := func(status int, code string, wait int) func() {
		return func() {
			c.server.Fail("notes/timeline", misskeytest.FakeFailure{Status: status, Code: code, RetryAfter: wait})
		}
	}
	home := "timeline home --owner alice --account " + account
	for _, test := range []struct {
		prepare func()
		code    int
		says    string
		args    string
	}{
		{nil, exitUsage, "needs a command", "note"},
		{nil, exitUsage, "--account", "timeline home"},
		{nil, exitUsage, "--account", "note show n1"},
		{nil, exitUsage, "--owner", "timeline home --account " + account},
		{nil, exitUsage, "home, local, social or global", "timeline public --owner alice --account " + account},
		{nil, exitUsage, "limit must be between 1 and 100", home + " --limit 101"},
		{nil, exitUsage, "after", home + " --after a --since b"},
		{nil, exitUsage, "after is not the id of a note", home + " --after ../a"},
		{nil, exitNotFound, "not found", "timeline home --account nobody@" + c.server.Host},
		{nil, exitNotFound, "NO_SUCH_NOTE", "note show n1 --owner alice --account " + account},
		{fail(http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", 90), exitRefused, "try again in 1m30s", home},
		{fail(http.StatusForbidden, "PERMISSION_DENIED", 0), exitRefused, "set-key", home},
		{fail(http.StatusBadRequest, "LTL_DISABLED", 0), exitRefused, "turned this timeline off", home},
		{fail(http.StatusInternalServerError, "INTERNAL_ERROR", 0), exitFailure, "server unavailable", home},
		{func() { fail(0, "", 0)(); c.server.Revoke(key) }, exitRefused, "set-key", home},
		{nil, exitRefused, "needs a new key", home},
	} {
		if test.prepare != nil {
			test.prepare()
		}
		if _, errOut := c.run(test.code, "", strings.Fields(test.args)...); !strings.Contains(errOut, test.says) {
			t.Errorf("%s: got %q, want %q", test.args, errOut, test.says)
		}
	}
}
