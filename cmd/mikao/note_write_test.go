package main

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func TestNotePost(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := connection.Account
	out, _ := c.run(exitOK, "", "note", "post", "hello\nworld", "--account", account)
	if !strings.HasPrefix(out, "Posted as "+account+":\n    The ali (@ali), ") || !strings.Contains(out, "\n        world\n") {
		t.Errorf("got\n%s", out)
	}
	picture, text := filepath.Join(t.TempDir(), "sun.png"), filepath.Join(t.TempDir(), "a.txt")
	for _, path := range []string{picture, text} {
		if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, _ = c.run(exitOK, "from a pipe\n", "note", "post", "-", "--account", account, "--json", "--visibility", "specified",
		"--to", "@uma", "--to", "uma", "--cw", "careful", "--local-only", "--file", picture, "--file", text, "--description", "A sun", "--sensitive",
		"--choice", "a", "--choice", "b", "--multiple")
	posted := decode[api.Posted](t, out)
	if posted.Account != account || posted.Note == nil || posted.Note.Visibility != misskey.VisibilitySpecified || len(posted.Note.Files) != 2 {
		t.Errorf("got %+v", posted)
	}
	want := misskeytest.FakePost{
		ID: posted.ID, By: "ali", Text: "from a pipe", CW: "careful", Visibility: "specified", VisibleUserIDs: []string{"iduma"}, LocalOnly: true,
		FileIDs: []string{"f00001", "f00002"}, Poll: &misskeytest.FakePoll{Choices: []string{"a", "b"}, Multiple: true},
	}
	if got := c.server.Posts()[1]; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	files := c.server.Files()
	if files[0].Name != "sun.png" || files[0].Comment != "A sun" || files[1].Comment != "" || !files[1].Sensitive {
		t.Errorf("got %+v", files)
	}
	// A file alone will do.
	c.run(exitOK, "", "note", "post", "--account", account, "--file", text)

	out, _ = c.run(exitOK, "", "audit", "list", "--json")
	if strings.Contains(out, "world") || strings.Contains(out, "pipe") || !strings.Contains(out, `"connection.post"`) || !strings.Contains(out, `"connection.upload"`) {
		t.Errorf("recorded %s", out)
	}
}

func TestNoteAbout(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	ids := c.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "at home", More: map[string]any{"visibility": "home"}},
		misskeytest.FakeNote{By: "uma", Text: "direct", More: map[string]any{"visibility": "specified", "visibleUserIds": []string{"idali", "idvic"}}},
		misskeytest.FakeNote{By: "uma", Text: "?", More: map[string]any{"poll": map[string]any{"choices": []map[string]any{{"text": "a", "votes": 0}, {"text": "b", "votes": 0}}}}},
	)
	run := func(code int, args ...string) (string, string) {
		t.Helper()
		return c.run(code, "", append([]string{"note", "--account", connection.Account}, args...)...)
	}
	run(exitOK, "reply", ids[0], "a reply")
	run(exitOK, "reply", ids[1], "a direct reply")
	run(exitOK, "quote", ids[0], "a quote", "--visibility", "followers")
	out, _ := run(exitOK, "renote", ids[0], "--json")
	renote := decode[api.Posted](t, out)
	var got []string
	for _, p := range c.server.Posts() {
		got = append(got, strings.Join([]string{p.Text, p.Visibility, p.ReplyID, p.RenoteID, strings.Join(p.VisibleUserIDs, "+")}, " "))
	}
	want := []string{
		"a reply home " + ids[0] + "  ", "a direct reply specified " + ids[1] + "  iduma+idvic",
		"a quote followers  " + ids[0] + " ", " home  " + ids[0] + " ",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	out, _ = run(exitOK, "react", ids[0], "👍")
	if !strings.HasPrefix(out, "Reacted as "+connection.Account+":") || !strings.Contains(out, "👍 1 (one is yours)") {
		t.Errorf("got\n%s", out)
	}
	if out, _ = run(exitOK, "unreact", ids[0]); strings.Contains(out, "👍") {
		t.Errorf("got\n%s", out)
	}
	if out, _ = run(exitOK, "vote", ids[2], "2"); !strings.Contains(out, "Choice 2: b (1 vote), chosen") {
		t.Errorf("got\n%s", out)
	}
	out, _ = run(exitOK, "delete", renote.ID, "--yes")
	if out != "Deleted as "+connection.Account+": "+renote.ID+"\n" {
		t.Errorf("got %q", out)
	}
	posts := len(c.server.Posts())

	for _, test := range []struct {
		code int
		says string
		args []string
	}{
		{exitUsage, "there is no text", []string{"post"}},
		{exitUsage, "there is no text", []string{"reply", ids[0]}},
		{exitUsage, "more descriptions", []string{"post", "x", "--description", "y"}},
		{exitUsage, "--choice", []string{"post", "x", "--open-for", "1h"}},
		{exitUsage, "2 to 10", []string{"post", "x", "--choice", "a"}},
		{exitUsage, "visibility", []string{"post", "x", "--visibility", "all"}},
		{exitUsage, "direct note", []string{"post", "x", "--to", "@uma"}},
		{exitUsage, "must be one of [home followers specified]", []string{"reply", ids[0], "x", "--visibility", "public"}},
		{exitUsage, "no such file", []string{"post", "x", "--file", "/missing"}},
		{exitUsage, "regular file", []string{"post", "x", "--file", "/"}},
		{exitUsage, "add --yes", []string{"delete", ids[0]}},
		{exitUsage, "its number", []string{"vote", ids[2], "a"}},
		{exitUsage, "its number", []string{"vote", ids[2], "0"}},
		{exitUsage, "must be an emoji", []string{"react", ids[0], "good"}},
		{exitRefused, "by somebody else", []string{"delete", ids[0], "--yes"}},
		{exitRefused, "renoted or quoted", []string{"renote", ids[1]}},
		{exitRefused, "voted already", []string{"vote", ids[2], "1"}},
		{exitNotFound, connection.Account, []string{"reply", "n9", "x"}},
	} {
		if _, errOut := run(test.code, test.args...); !strings.Contains(errOut, test.says) {
			t.Errorf("%v: got %q, want %q", test.args, errOut, test.says)
		}
	}
	c.run(exitUsage, "", "note", "post", "x") // Without an account.
	if n := len(c.server.Posts()) - posts; n != 0 {
		t.Errorf("%d more notes were posted", n)
	}
}

// Scripts repeat what fails, so they have to know this case apart.
func TestNotePostWithoutAnAnswer(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusInternalServerError, After: true})
	path := filepath.Join(t.TempDir(), "a")
	if err := os.WriteFile(path, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut := c.run(exitUnknown, "", "note", "post", "x", "--file", path, "--account", connection.Account)
	for _, want := range []string{connection.Account, "look before you try again", "1 file was uploaded"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("got %q without %q", errOut, want)
		}
	}
	if n := len(c.server.Posts()); n != 1 {
		t.Errorf("%d notes", n)
	}
}

// fullDisk refuses what is written to it.
type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// Whoever took this for a failure would post the note again.
func TestPostedButNotShown(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	for i, option := range []string{"--json", "--json=false"} {
		var errOut bytes.Buffer
		args := []string{"note", "post", "x", "--account", connection.Account, option}
		if code := run(t.Context(), args, strings.NewReader(""), fullDisk{}, &errOut); code != exitNotShown {
			t.Errorf("%s: exit code %d", option, code)
		}
		if !strings.Contains(errOut.String(), "it was done") {
			t.Errorf("%s: got %q", option, errOut.String())
		}
		if n := len(c.server.Posts()); n != i+1 {
			t.Errorf("%s: %d notes", option, n)
		}
	}
}

func TestNotesThatCannotStay(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	id := c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "local", More: map[string]any{"localOnly": true}})[0]
	c.server.SetIgnoring("localOnly")
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"note", "post", "x", "--local-only"},
		{"note", "post", "x", "--local-only", "--file", path},
		{"note", "reply", id, "x", "--file", path},
		{"note", "renote", id},
		{"schedule", "post", "x", "--local-only", "--at", time.Now().Add(time.Hour).Format(time.RFC3339)},
	} {
		_, errOut := c.run(exitRefused, "", append(args, "--account", connection.Account)...)
		if !strings.Contains(errOut, "to other servers too") {
			t.Errorf("%v: got %s", args, errOut)
		}
	}
	if posts, files := c.server.Posts(), c.server.Files(); len(posts)+len(files) != 0 {
		t.Errorf("sent were %+v and %+v", posts, files)
	}
}

func TestNoteForOthersThanChosen(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.SetMaking(map[string]any{"localOnly": false})
	out, errOut := c.run(exitOK, "", "note", "post", "x", "--local-only", "--json", "--account", connection.Account)
	if warning := decode[api.Posted](t, out).Warning; !strings.Contains(warning, "does not stay") || errOut != warning+"\n" {
		t.Errorf("got %q and %q", warning, errOut)
	}
}

// The page of one account has the copy of what another one has written.
func TestNoteDeleteFindsTheOriginal(t *testing.T) {
	c := newAccountCLI(t)
	ali, _ := c.connect("alice", c.server, "ali")
	cat, _ := c.connect("alice", c.other, "cat")
	original := c.other.AddNotes(misskeytest.FakeNote{By: "cat", Text: "the original"})[0]
	copied := c.server.AddNotes(misskeytest.FakeNote{By: "cat", Host: "short.example", Text: "a copy",
		More: map[string]any{"uri": c.other.URL + "/notes/" + original}})[0]
	out, _ := c.run(exitOK, "", "note", "delete", copied, "--account", ali.Account, "--yes", "--json")
	if got := decode[api.DeletedNote](t, out); got.Account != cat.Account || got.ID != original {
		t.Errorf("got %+v", got)
	}
	c.run(exitNotFound, "", "note", "show", original, "--account", cat.Account)
	c.run(exitOK, "", "note", "show", copied, "--account", ali.Account)
	theirs := c.server.AddNotes(misskeytest.FakeNote{By: "eve", Host: "x.example", Text: "hers"})[0]
	c.run(exitRefused, "", "note", "delete", theirs, "--account", ali.Account, "--yes")
}

func TestNoteDeleteEverywhere(t *testing.T) {
	c := newAccountCLI(t)
	ali, _ := c.connect("alice", c.server, "ali")
	cat, _ := c.connect("alice", c.other, "cat")
	post := func() (one, two string) {
		t.Helper()
		out, _ := c.run(exitOK, "", "crosspost", "post", "x", "--account", ali.Account, "--account", cat.Account, "--json")
		results := decode[api.CrossPostResults](t, out).Results
		return results[0].NoteID, results[1].NoteID
	}
	remove := func(code int, id string, more ...string) (out, errOut string) {
		t.Helper()
		return c.run(code, "", append([]string{"note", "delete", id, "--account", ali.Account, "--yes"}, more...)...)
	}
	outcomes := func(out string) (got []service.DeletionOutcome) {
		t.Helper()
		for _, r := range decode[api.Deletions](t, out).Results {
			got = append(got, r.Outcome)
		}
		return got
	}

	one, two := post()
	out, _ := remove(exitOK, one, "--everywhere", "--json")
	if got := outcomes(out); !slices.Equal(got, []service.DeletionOutcome{service.NoteDeleted, service.NoteDeleted}) {
		t.Errorf("got %s", out)
	}
	c.run(exitNotFound, "", "note", "show", two, "--account", cat.Account)

	// Without the flag, the other one is only named.
	one, two = post()
	if _, errOut := remove(exitOK, one); !strings.Contains(errOut, cat.Account+" has posted it too, as "+two) {
		t.Errorf("got %q", errOut)
	}
	c.run(exitOK, "", "note", "show", two, "--account", cat.Account)

	one, two = post()
	c.other.Fail("notes/delete", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	out, errOut := remove(exitUnknown, one, "--everywhere")
	if !strings.Contains(out, ali.Account+": deleted "+one) || !strings.Contains(out, cat.Account+": unknown, "+two) || !strings.Contains(errOut, "safely try again:\n  mikao note delete "+two+" --account "+cat.Account) {
		t.Errorf("got %q and %q", out, errOut)
	}
	c.other.Fail("notes/delete", misskeytest.FakeFailure{})
	c.run(exitNotFound, "", "note", "delete", one, "--account", ali.Account, "--yes") // It cannot name the rest any more.
	c.run(exitOK, "", "note", "delete", two, "--account", cat.Account, "--yes")

	// What cannot be shown is not deleted.
	one, two = post()
	c.other.Fail("notes/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	out, errOut = remove(exitPartly, one, "--everywhere")
	if !strings.Contains(out, cat.Account+": not deleted, "+two) || !strings.Contains(errOut, "not deleted by "+cat.Account) {
		t.Errorf("got %q and %q", out, errOut)
	}
	c.other.Fail("notes/show", misskeytest.FakeFailure{})
	c.run(exitOK, "", "note", "delete", two, "--account", cat.Account, "--yes")
}
