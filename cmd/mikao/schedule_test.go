package main

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func TestScheduleCommands(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := connection.Account
	run := func(code int, args ...string) (string, string) {
		t.Helper()
		return c.run(code, "from a pipe\n", append([]string{"schedule", "--account", account}, args...)...)
	}
	asJSON := func(args ...string) api.ScheduledPost {
		t.Helper()
		out, _ := run(exitOK, append(args, "--json")...)
		return decode[api.ScheduledPost](t, out)
	}
	at := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Minute)
	path := filepath.Join(t.TempDir(), "sun.png")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := asJSON("post", "-", "--at", at.In(time.FixedZone("", 9*3600)).Format("2006-01-02T15:04-07:00"), "--visibility", "specified",
		"--to", "@uma", "--cw", "careful", "--file", path, "--description", "A sun", "--choice", "a", "--choice", "b", "--open-for", "1h")
	if p.Account != account || p.State != service.ScheduledPending || !p.At.Equal(at) || p.Post.Text != "from a pipe" || p.Post.CW != "careful" ||
		p.Recipients[0].Username != "uma" || p.Files[0] != (service.ScheduledFile{ID: "f00001", Name: "sun.png", Description: "A sun"}) ||
		p.Post.Poll.OpenFor != 3600 || p.Problem != nil || p.RetryAt != nil {
		t.Errorf("got %+v", p)
	}
	out, _ := run(exitOK, "show", p.ID)
	for _, want := range []string{"ID: " + p.ID, "State: pending", "To: @uma", "File: sun.png A sun", "Choice 2: b", "Text:\n        from a pipe\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing in\n%s", want, out)
		}
	}

	// What is not named stays.
	edited := asJSON("edit", p.ID, "--cw", "")
	edited.Version, edited.ChangedAt, p.Post.CW = p.Version, p.ChangedAt, ""
	if !reflect.DeepEqual(edited, p) {
		t.Errorf("got %+v, want %+v", edited, p)
	}
	edited = asJSON("edit", p.ID, "new text", "--at", at.Add(time.Hour).Format(time.RFC3339), "--visibility", "home", "--no-files", "--no-poll")
	if edited.Post.Text != "new text" || edited.Post.Visibility != "home" || !edited.At.Equal(at.Add(time.Hour)) ||
		len(edited.Files)+len(edited.Recipients)+len(edited.Post.FileIDs) != 0 || edited.Post.Poll != nil {
		t.Errorf("got %+v", edited)
	}
	target := c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x"})[0]
	reply := asJSON("reply", target, "a reply", "--at", at.Format(time.RFC3339))
	quote := asJSON("quote", target, "a quote", "--at", at.Format(time.RFC3339))
	if reply.Post.ReplyID != target || quote.Post.QuoteID != target {
		t.Errorf("got %+v and %+v", reply, quote)
	}
	c.server.DeleteNote(target)
	run(exitNotFound, "edit", reply.ID, "again")
	if got := asJSON("edit", reply.ID, "--no-reply"); got.Post.ReplyID != "" || got.Post.Text != "a reply" {
		t.Errorf("got %+v", got)
	}

	c.setState(quote.ID, "unknown")
	run(exitRefused, "retry", quote.ID)
	if got := asJSON("resolve", quote.ID, "not-posted"); got.State != service.ScheduledPending || !got.At.Equal(at) {
		t.Errorf("got %+v", got)
	}
	c.setState(quote.ID, "unknown")
	if got := asJSON("resolve", quote.ID, "posted"); got.State != service.ScheduledPosted || got.Post != nil {
		t.Errorf("got %+v", got)
	}
	c.setState(reply.ID, "failed")
	if got := asJSON("retry", reply.ID); got.State != service.ScheduledPending || time.Since(got.At) > time.Minute {
		t.Errorf("got %+v", got)
	}
	_, errOut := run(exitUsage, "cancel", reply.ID)
	if !strings.Contains(errOut, "--yes") {
		t.Errorf("got %q", errOut)
	}
	if got := asJSON("cancel", reply.ID, "--yes"); got.State != service.ScheduledCancelled || got.Post != nil {
		t.Errorf("got %+v", got)
	}
	// People read the American spelling; the value in JSON stays as it is.
	if out, _ = run(exitOK, "show", reply.ID); !strings.Contains(out, "State: canceled") {
		t.Errorf("got\n%s", out)
	}

	out, _ = run(exitOK, "list")
	if want := `^TIME +STATE +ID +TEXT\n\S+ \S+ \S+ +pending +` + p.ID + ` +new text\n\S+ \S+ \S+ +posted +` + quote.ID + `\n$`; !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	out, _ = run(exitOK, "list", "--json")
	if list := decode[api.ScheduledPosts](t, out); len(list.Waiting) != 1 || len(list.Posted) != 1 {
		t.Errorf("got %+v", list)
	}

	files := len(c.server.Files())
	for _, test := range []struct {
		code int
		says string
		args []string
	}{
		{exitUsage, "--at", []string{"post", "x"}},
		{exitUsage, "2026-12-31T18:00+09:00", []string{"post", "x", "--at", "tomorrow", "--file", path}},
		{exitUsage, "in the past", []string{"post", "x", "--at", "2020-01-01T00:00Z", "--file", path}},
		{exitUsage, "a year", []string{"post", "x", "--at", "2100-01-01T00:00Z", "--file", path}},
		{exitUsage, "by its id", []string{"show", "1"}},
		{exitUsage, "posted", []string{"resolve", p.ID, "perhaps"}},
		{exitUsage, "visibility", []string{"edit", p.ID, "--visibility", "all"}},
		{exitUsage, "--choice", []string{"edit", p.ID, "--multiple"}},
		{exitUsage, "text", []string{"edit", p.ID, " "}},
		{exitNotFound, account, []string{"show", "00000000-0000-4000-8000-000000000000"}},
		{exitRefused, "waits for its time", []string{"resolve", p.ID, "posted"}},
		{exitRefused, "canceled", []string{"edit", reply.ID, "x"}},
		{exitRefused, "posted already", []string{"cancel", quote.ID, "--yes"}},
	} {
		if _, errOut := run(test.code, test.args...); !strings.Contains(errOut, test.says) {
			t.Errorf("%v: got %q, want %q", test.args, errOut, test.says)
		}
	}
	if n := len(c.server.Files()); n != files {
		t.Errorf("%d files were uploaded for nothing", n-files)
	}
	if posts := c.server.Posts(); len(posts) != 0 {
		t.Errorf("posted were %+v", posts)
	}
}

func (c *cli) setState(id, state string) {
	c.t.Helper()
	if _, err := c.pool.Exec(c.t.Context(), "UPDATE scheduled_posts SET state = $2 WHERE id = $1", id, state); err != nil {
		c.t.Fatal(err)
	}
}

func TestParseTime(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]string{
		"2026-12-31T18:00+09:00":       "2026-12-31T09:00:00Z",
		"2026-12-31T18:00:30Z":         "2026-12-31T18:00:30Z",
		" 2026-12-31 18:00:00 +07:00 ": "2026-12-31T11:00:00Z", // as mikao prints it
		"2026-12-31T18:00":             "2026-12-31T17:00:00Z assumed",
		"2026-07-01 18:00:10":          "2026-07-01T16:00:10Z assumed",
		// Clocks go from 02:00 to 03:00 on 2027-03-28.
		"2027-03-28T01:59": "2027-03-28T00:59:00Z assumed",
		"2027-03-28T02:00": "does not exist",
		"2027-03-28T02:59": "does not exist",
		"2027-03-28T03:00": "2027-03-28T01:00:00Z assumed",
		// And from 03:00 to 02:00 on 2027-10-31.
		"2027-10-31T01:59":       "2027-10-30T23:59:00Z assumed",
		"2027-10-31T02:30":       "add the offset +02:00 or +01:00",
		"2027-10-31T02:30+01:00": "2027-10-31T01:30:00Z",
		"2027-10-31T03:00":       "2027-10-31T02:00:00Z assumed",
		"2027-02-30T03:00":       "must be like",
		"31.12.2026 18:00":       "must be like",
		"2026-12-31":             "must be like",
		"":                       "must be like",
	} {
		at, assumed, err := parseTime(text, berlin)
		got := at.UTC().Format(time.RFC3339)
		if assumed {
			got += " assumed"
		}
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, want) {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}

func TestScheduleTellsWhichTimeZoneItTook(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	local := time.Now().Add(100 * time.Hour).Format("2006-01-02T15:04")
	out, errOut := c.run(exitOK, "", "schedule", "post", "x", "--account", connection.Account, "--at", local)
	at, err := time.ParseInLocation("2006-01-02T15:04", local, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	if want := formatTime(at); !strings.Contains(errOut, "taken as "+want) || !strings.Contains(out, "Time: "+want) {
		t.Errorf("got %q and\n%s", errOut, out)
	}
}
