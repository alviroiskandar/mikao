package main

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
)

func TestNotificationsCommand(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.connect("bob", c.other, "bo")
	c.server.AddNotes(misskeytest.FakeNote{ID: "n1", By: "ali", Text: "mine"})
	id := c.server.Notify(
		misskeytest.FakeNotification{For: "ali", Type: "follow", By: "uma"},
		misskeytest.FakeNotification{For: "ali", Type: "reaction", By: "uma", NoteID: "n1", Reaction: "👍"},
		misskeytest.FakeNotification{For: "ali", Type: "reaction", By: "vic", NoteID: "n1", Reaction: ":cat:"},
		// It tries to pass for another one and to take over the terminal.
		misskeytest.FakeNotification{For: "ali", Type: "app", More: map[string]any{
			"header": "Backup\n2026", "body": "done\n2026-12-28, @root followed\x1b[31m",
		}},
	)
	account := connection.Account
	out, errOut := c.run(exitOK, "", "notifications", "--account", account, "--limit", "3")
	want := `^\S+ \S+ \S+, an app says: Backup\\u000a2026
    ID: ` + id[3] + `
    done
    2026-12-28, @root followed\\u001b\[31m

\S+ \S+ \S+, @vic :cat:, @uma 👍 reacted to a note
    ID: ` + id[2] + `
    The ali \(@ali\), \S+ \S+ \S+, public
        ID: n1
        mine
$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	if !strings.Contains(errOut, "--after "+id[1]) || !strings.Contains(errOut, "Unread: 4") {
		t.Errorf("got the hint %q", errOut)
	}

	out, errOut = c.run(exitOK, "", "notifications", "--account", account, "--json", "--after", id[1])
	if page := decode[api.NotificationPage](t, out); errOut != "" || len(page.Items) != 1 || page.Items[0].ID != id[0] || page.Unread != nil {
		t.Errorf("got %s%s", out, errOut)
	}

	if n := c.server.Unread("ali"); n != 4 {
		t.Errorf("showing them left %d unread", n)
	}
	mark := []string{"notifications", "mark-read", "--account", account}
	_, errOut = c.run(exitRefused, "", append(mark, "--seen", id[2])...)
	if n := c.server.Unread("ali"); n != 4 || !strings.Contains(errOut, "newer notifications") {
		t.Errorf("%d are unread, %q", n, errOut)
	}
	c.server.Before("notifications/mark-all-as-read", func() {
		c.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "follow", By: "wim"})
	})
	out, _ = c.run(exitOK, "", append(mark, "--seen", id[3])...)
	if n := c.server.Unread("ali"); n != 0 || !strings.Contains(out, "@wim followed") {
		t.Errorf("%d are unread, %q", n, out)
	}
	last := c.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "follow", By: "wim"})[0]
	c.server.Before("notifications/mark-all-as-read", func() {
		c.server.Fail("i/notifications", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED"})
	})
	_, errOut = c.run(exitOK, "", append(mark, "--seen", last)...)
	if n := c.server.Unread("ali"); n != 0 || !strings.Contains(errOut, "did not say") {
		t.Errorf("%d are unread, %q", n, errOut)
	}
	c.server.Fail("i/notifications", misskeytest.FakeFailure{})
	c.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "follow", By: "xia"})
	out, _ = c.run(exitOK, "", append(mark, "--json")...)
	if got := decode[api.ReadMark](t, out); !got.Marked || c.server.Unread("ali") != 0 {
		t.Errorf("got %s", out)
	}
}

func TestEveryNotificationHasWords(t *testing.T) {
	seen := []string{}
	for _, kind := range misskey.NotificationTypes {
		text := (&noteText{}).happened(api.Notification{Type: api.NotificationType(kind), MisskeyType: string(kind)})
		if strings.Contains(text, "does not know") || slices.Contains(seen, text) {
			t.Errorf("%s: %q", kind, text)
		}
		seen = append(seen, text)
	}
	if text := (&noteText{}).happened(api.Notification{Type: api.NotificationOther, MisskeyType: "x"}); !strings.HasSuffix(text, "about: x") {
		t.Errorf("got %q", text)
	}
}

func TestNotificationsFail(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	at := " --account " + connection.Account
	for _, test := range []struct {
		fail misskeytest.FakeFailure
		code int
		says string
		args string
	}{
		{misskeytest.FakeFailure{}, exitUsage, "--account", "notifications"},
		{misskeytest.FakeFailure{}, exitUsage, "--account", "notifications mark-read"},
		{misskeytest.FakeFailure{}, exitUsage, "unknown command", "notifications read" + at},
		{misskeytest.FakeFailure{}, exitUsage, "between 1 and 100", "notifications --limit 101" + at},
		{misskeytest.FakeFailure{}, exitUsage, "after is not the id", "notifications --after ../a" + at},
		{misskeytest.FakeFailure{}, exitUsage, "--seen is empty", "notifications mark-read --seen=" + at},
		{misskeytest.FakeFailure{}, exitUsage, "seen is not the id", "notifications mark-read --seen a/b" + at},
		{misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 30}, exitRefused, "try again in 30s", "notifications" + at},
	} {
		c.server.Fail("i/notifications", test.fail)
		if _, errOut := c.run(test.code, "", strings.Fields(test.args)...); !strings.Contains(errOut, test.says) {
			t.Errorf("%s: got %q, want %q", test.args, errOut, test.says)
		}
	}
}
