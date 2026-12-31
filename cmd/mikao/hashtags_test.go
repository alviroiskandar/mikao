package main

import (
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
