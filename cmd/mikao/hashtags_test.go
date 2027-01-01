package main

import (
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/misskeytest"
)

func TestHashtagsCommand(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.SetHashtags(misskeytest.FakeHashtag{Tag: "caturday", UsersCount: 12}, misskeytest.FakeHashtag{Tag: "misskey", UsersCount: 3})
	out, _ := c.run(exitOK, "", "hashtags", "--account", connection.Account)
	if want := "HASHTAG    USERS\n#caturday  12\n#misskey   3\n"; out != want {
		t.Errorf("got\n%s", out)
	}
	out, _ = c.run(exitOK, "", "hashtags", "--account", connection.Account, "--json")
	if got := decode[api.Hashtags](t, out); len(got.Items) != 2 || got.Items[0] != (api.Hashtag{Name: "caturday", Users: 12}) {
		t.Errorf("got %+v", got)
	}
}

func TestHashtagCommand(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.AddNotes(
		misskeytest.FakeNote{ID: "n1", By: "uma", Text: "one #cats"}, misskeytest.FakeNote{ID: "n2", By: "uma", Text: "two"},
		misskeytest.FakeNote{ID: "n3", By: "uma", Text: "three #cats"},
	)
	out, errOut := c.run(exitOK, "", "hashtag", "cats", "--account", connection.Account, "--limit", "1")
	if !strings.Contains(out, "three #cats") || strings.Contains(out, "one #cats") || !strings.Contains(errOut, "--after n3") {
		t.Errorf("got\n%s%s", out, errOut)
	}
	out, _ = c.run(exitOK, "", "hashtag", "#cats", "--account", connection.Account, "--json", "--after", "n3")
	if got := decode[api.NotePage](t, out); len(got.Items) != 1 || got.Items[0].ID != "n1" {
		t.Errorf("got %+v", got)
	}
	c.run(exitUsage, "hashtag", "hashtag", "a b", "--account", connection.Account)
}
