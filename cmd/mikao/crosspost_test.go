package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func (c *accountCLI) posted() (texts []string) {
	for _, server := range []*misskeytest.Fake{c.server, c.other} {
		for _, p := range server.Posts() {
			texts = append(texts, p.By+": "+p.Text)
		}
	}
	return texts
}

func (c *accountCLI) wantPosted(what string, want ...string) {
	c.t.Helper()
	if got := c.posted(); strings.Join(got, "|") != strings.Join(want, "|") {
		c.t.Errorf("%s: %q was posted, want %q", what, got, want)
	}
}

func TestCrosspostPost(t *testing.T) {
	c := newAccountCLI(t)
	ali, _ := c.connect("alice", c.server, "ali")
	cat, _ := c.connect("alice", c.other, "cat")
	path := filepath.Join(t.TempDir(), "sun.png")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	both := []string{"--account", ali.Account, "--account", cat.Account}
	post := func(code int, args ...string) (string, string) {
		t.Helper()
		return c.run(code, "", append(append([]string{"crosspost", "post"}, args...), both...)...)
	}

	// Nothing is posted or uploaded if it does not fit all.
	for _, test := range []struct {
		code int
		says string
		args []string
	}{
		{exitUsage, "@bob@", []string{"hi @bob"}},
		{exitUsage, "--to is not possible", []string{"x", "--to", "@uma"}},
		{exitUsage, "--local-only is not possible", []string{"x", "--local-only"}},
		{exitUsage, "direct", []string{"x", "--visibility", "specified"}},
		{exitUsage, "none of the accounts", []string{"x", "--text", "eve@x.example=y"}},
		{exitUsage, "--text must be", []string{"x", "--text", "y"}},
		{exitUsage, "no text", nil},
	} {
		if test.args != nil {
			test.args = append(test.args, "--file", path)
		}
		if _, errOut := post(test.code, test.args...); !strings.Contains(errOut, test.says) {
			t.Errorf("%q: got\n%s", test.args, errOut)
		}
	}
	c.wantPosted("refused")
	if n := len(c.server.Files()) + len(c.other.Files()); n != 0 {
		t.Errorf("%d files were uploaded for nothing", n)
	}

	out, _ := post(exitOK, "hello :blob:", "--file", path, "--text", cat.Account+"=for = cats")
	if !strings.Contains(out, ali.Account+": posted, note ") || !strings.Contains(out, cat.Account+": posted, note ") {
		t.Errorf("got\n%s", out)
	}
	c.wantPosted("both", "ali: hello :blob:", "cat: for = cats")
	if a, b := c.server.Posts()[0].FileIDs, c.other.Posts()[0].FileIDs; len(a) != 1 || len(b) != 1 {
		t.Errorf("the files are %q and %q", a, b)
	}

	// One is refused, and one gives no answer.
	c.other.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "CONTAINS_PROHIBITED_WORDS"})
	out, errOut := post(exitPartly, "x", "--json")
	got := decode[api.CrossPostResults](t, out).Results
	if len(got) != 2 || got[0].Outcome != service.CrossPosted || got[1].Outcome != service.CrossRefused || got[1].Account != cat.Account || got[1].Problem == nil {
		t.Errorf("got %s", out)
	}
	if !strings.Contains(errOut, "not posted with "+cat.Account) || strings.Contains(errOut, ali.Account) {
		t.Errorf("got %q", errOut)
	}
	var lost bytes.Buffer
	args := append([]string{"crosspost", "post", "y"}, both...)
	if code := run(t.Context(), args, strings.NewReader(""), fullDisk{}, &lost); code != exitNotShown || !strings.Contains(lost.String(), "not posted with "+cat.Account) {
		t.Errorf("on a full disk: got %d, %q", code, lost.String())
	}
	c.other.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	if _, errOut := post(exitUnknown, "z"); !strings.Contains(errOut, "not known") || !strings.Contains(errOut, cat.Account) {
		t.Errorf("got %q", errOut)
	}
	c.other.Fail("notes/create", misskeytest.FakeFailure{})

	c.run(exitOK, "", "account", "disable", cat.Account)
	_, errOut = post(exitRefused, "x")
	if !strings.Contains(errOut, cat.Account+": not posted: ") || !strings.Contains(errOut, "nothing was posted") {
		t.Errorf("got\n%s", errOut)
	}
	// Nothing was done, so that is what counts, also if it cannot be printed.
	if code := run(t.Context(), args, strings.NewReader(""), fullDisk{}, &lost); code != exitRefused {
		t.Errorf("got the exit code %d", code)
	}
	c.run(exitUsage, "", "crosspost", "post", "x")
	c.run(exitNotFound, "", "crosspost", "post", "x", "--account", "eve@x.example")
}

func TestCrosspostSets(t *testing.T) {
	c := newAccountCLI(t)
	ali, _ := c.connect("alice", c.server, "ali")
	cat, _ := c.connect("alice", c.other, "cat")
	c.connect("bob", c.other, "bob")
	c.run(exitOK, "", "crosspost", "sets", "save", "News", "--account", ali.Account, "--account", cat.Account)
	c.run(exitRefused, "", "crosspost", "sets", "save", "news", "--account", ali.Account)
	out, _ := c.run(exitOK, "", "crosspost", "sets", "list", "--owner", "alice")
	if !strings.Contains(out, "News") || !strings.Contains(out, ali.Account+", "+cat.Account) {
		t.Errorf("got\n%s", out)
	}
	c.run(exitUsage, "", "crosspost", "sets", "list")
	if out, _ := c.run(exitOK, "", "crosspost", "sets", "list", "--owner", "bob", "--json"); len(decode[api.AccountSets](t, out).Items) != 0 {
		t.Errorf("got %s", out)
	}
	c.run(exitOK, "", "crosspost", "post", "hi", "--set", "news")
	c.wantPosted("with the set", "ali: hi", "cat: hi")

	c.run(exitUsage, "", "crosspost", "sets", "change", "news")
	c.run(exitOK, "", "crosspost", "sets", "change", "news", "--name", "Old news")
	c.run(exitNotFound, "", "crosspost", "post", "hi", "--set", "news")
	c.run(exitOK, "", "account", "remove", cat.Account, "--yes")
	if _, errOut := c.run(exitRefused, "", "crosspost", "post", "hi", "--set", "old news"); !strings.Contains(errOut, "were removed") {
		t.Errorf("got %q", errOut)
	}
	if out, _ := c.run(exitOK, "", "crosspost", "sets", "list", "--owner", "alice"); !strings.Contains(out, "and 1 removed since") {
		t.Errorf("got\n%s", out)
	}
	c.run(exitOK, "", "crosspost", "sets", "change", "old news", "--account", ali.Account)
	c.run(exitOK, "", "crosspost", "post", "again", "--set", "old news")
	c.run(exitOK, "", "crosspost", "sets", "delete", "old news")
	c.run(exitNotFound, "", "crosspost", "sets", "delete", "old news")
	out, _ = c.run(exitOK, "", "audit", "list", "--json")
	if !strings.Contains(out, "user.save_account_set") || !strings.Contains(out, "user.delete_account_set") {
		t.Errorf("recorded %s", out)
	}
}

func TestCrosspostLater(t *testing.T) {
	c := newAccountCLI(t)
	ali, _ := c.connect("alice", c.server, "ali")
	bo, _ := c.connect("alice", c.server, "bo")
	cat, _ := c.connect("alice", c.other, "cat")
	at := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	all := []string{"--account", ali.Account, "--account", bo.Account, "--account", cat.Account}
	c.run(exitUsage, "", append([]string{"crosspost", "post", "hi @bob", "--at", at}, all...)...)
	out, _ := c.run(exitOK, "", append([]string{"crosspost", "post", "hello", "--at", at, "--text", cat.Account + "=for cats", "--cw", "careful", "--json"}, all...)...)
	made := decode[api.CrossPostResults](t, out).Results
	id := made[0].Scheduled.ID
	show := func(i int) api.ScheduledPost {
		t.Helper()
		out, _ := c.run(exitOK, "", "schedule", "show", made[i].Scheduled.ID, "--account", made[i].Account, "--json")
		return decode[api.ScheduledPost](t, out)
	}
	if got := show(2); len(got.Together) != 3 || !got.OwnText || got.Post.Text != "for cats" {
		t.Errorf("got %+v", got)
	}
	if out, _ := c.run(exitOK, "", "schedule", "show", id, "--account", ali.Account); !strings.Contains(out, "Scheduled together with: "+cat.Account) {
		t.Errorf("got\n%s", out)
	}

	// The texts of their own and what is not named stay.
	c.run(exitOK, "", "crosspost", "edit", made[2].Scheduled.ID, "new", "--account", cat.Account, "--visibility", "home")
	for i, want := range []string{"new", "new", "for cats"} {
		if got := show(i); got.Post.Text != want || got.Post.Visibility != "home" || got.Post.CW != "careful" {
			t.Errorf("%d: got %+v", i, got.Post)
		}
	}

	// One is out already.
	if _, err := c.pool.Exec(t.Context(), "UPDATE scheduled_posts SET state = 'posted', content = NULL WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if _, errOut := c.run(exitRefused, "", "crosspost", "edit", id, "newer", "--account", ali.Account); !strings.Contains(errOut, ali.Account+" (posted)") {
		t.Errorf("got %q", errOut)
	}
	if got := show(1); got.Post.Text != "new" {
		t.Errorf("got %+v", got.Post)
	}
	c.run(exitOK, "", "crosspost", "edit", id, "newer", "--rest", "--account", ali.Account)
	if got := show(1); got.Post.Text != "newer" {
		t.Errorf("got %+v", got.Post)
	}
	c.run(exitUsage, "", "crosspost", "cancel", id, "--account", ali.Account)
	out, errOut := c.run(exitPartly, "", "crosspost", "cancel", id, "--account", ali.Account, "--yes")
	if !strings.Contains(out, bo.Account+": cancelled") || !strings.Contains(errOut, "not cancelled with "+ali.Account) {
		t.Errorf("got\n%s%s", out, errOut)
	}
	if got := show(1); got.State != service.ScheduledCancelled {
		t.Errorf("got %+v", got)
	}
	c.run(exitRefused, "", "crosspost", "cancel", id, "--account", ali.Account, "--yes")
	c.wantPosted("nothing is due")
}
