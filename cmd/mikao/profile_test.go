package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/misskeytest"
)

func TestProfileShow(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := connection.Account
	c.server.AddUsers(misskeytest.FakeUser{Username: "Uma", Host: "remote.example", Locked: true, More: map[string]any{
		"name": "U\x1bma", "isBot": true, "movedTo": "idvic", "isMuted": true, "followersVisibility": "private",
		// It tries to pass for what mikao says.
		"description": "Hello\nNotes: 7", "location": "Here", "birthday": "2000-02-29", "notesCount": 3,
		"fields": []map[string]string{{"name": "site", "value": "https://uma.example"}},
	}})
	c.server.AddFollow("Uma", "ali")
	out, _ := c.run(exitOK, "", "profile", "show", "@uma@REMOTE.example", "--account", account)
	out = regexp.MustCompile(`since: .*`).ReplaceAllString(out, "since: TIME")
	const want = `U\u001bma (@Uma@remote.example)
    ID: idUma
    It is a bot.
    The user approves who follows them.
    The user has moved to @vic
    Relation: follows the account, muted by the account
    Notes: 3
    Followers: hidden
    Following: 1
    Known to the server since: TIME
    Page: https://remote.example/users/Uma
    Birthday:
        2000-02-29
    Location:
        Here
    Description:
        Hello
        Notes: 7
    Field:
        site
        https://uma.example
`
	if out != want {
		t.Errorf("got\n%s", out)
	}
	out, _ = c.run(exitOK, "", "profile", "show", "Uma@remote.example", "--account", account, "--json")
	if got := decode[api.Profile](t, out); got.Acct != "Uma@remote.example" || got.FollowersCount != nil || !got.Relation.Followed || got.MovedTo.Username != "vic" {
		t.Errorf("got %+v", got)
	}

	c.server.AddFollowRequest("bo", "ali")
	out, _ = c.run(exitOK, "", "profile", "show", "ali", "--account", account)
	for _, says := range []string{"the account itself", "follow-requests list", "/settings/profile", "Registered: "} {
		if !strings.Contains(out, says) {
			t.Errorf("no %q in\n%s", says, out)
		}
	}
}

func TestProfileLists(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := connection.Account
	c.server.AddNotes(
		misskeytest.FakeNote{ID: "n1", By: "uma", Text: "first"},
		misskeytest.FakeNote{ID: "n2", By: "vic", Text: "other"},
		misskeytest.FakeNote{ID: "n3", By: "uma", Text: "reply", ReplyID: "n2"},
		misskeytest.FakeNote{ID: "n4", By: "uma", Text: "second"},
	)
	c.server.AddFollow("bo", "uma")
	c.server.AddFollow("ali", "uma")
	c.server.AddFollow("uma", "ali")
	out, errOut := c.run(exitOK, "", "profile", "notes", "uma", "--account", account, "--limit", "1")
	if !strings.Contains(out, "second") || strings.Contains(out, "first") || !strings.Contains(errOut, "--after n4") {
		t.Errorf("got %s%s", out, errOut)
	}
	out, _ = c.run(exitOK, "", "profile", "notes", "uma", "--account", account, "--json")
	if got := decode[api.NotePage](t, out).Items; len(got) != 2 {
		t.Errorf("got %+v", got)
	}
	out, _ = c.run(exitOK, "", "profile", "notes", "uma", "--account", account, "--json", "--replies", "--after", "n4", "--limit", "1")
	if got := decode[api.NotePage](t, out).Items; len(got) != 1 || got[0].ID != "n3" {
		t.Errorf("got %+v", got)
	}

	out, errOut = c.run(exitOK, "", "profile", "followers", "uma", "--account", account, "--limit", "1")
	if out != "USER  NAME         RELATION\n@ali  seen by ali\n" || !strings.Contains(errOut, "--after f") {
		t.Errorf("got %s%s", out, errOut)
	}
	out, _ = c.run(exitOK, "", "profile", "followers", "uma", "--account", account, "--json")
	if got := decode[api.Page[api.ListedUser]](t, out); len(got.Items) != 2 || got.Items[0].Relation != nil || got.Items[1].Relation == nil || got.Next != nil {
		t.Errorf("got %+v", got)
	}
	out, _ = c.run(exitOK, "", "profile", "following", "ali", "--account", account)
	if !strings.Contains(out, "@uma  seen by ali  followed by the account, follows the account\n") {
		t.Errorf("got %s", out)
	}
	c.server.AddUsers(misskeytest.FakeUser{Username: "uma", More: map[string]any{"followersVisibility": "private"}})
	if _, errOut = c.run(exitRefused, "", "profile", "followers", "uma", "--account", account); !strings.Contains(errOut, "hides this list") {
		t.Errorf("got %s", errOut)
	}
}

func TestFollowCommands(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := connection.Account
	c.server.AddUsers(misskeytest.FakeUser{Username: "shy", Locked: true})
	says := func(want string, args ...string) {
		t.Helper()
		if out, _ := c.run(exitOK, "", append(args, "--account", account)...); out != want+"\n" {
			t.Errorf("%v: got %q", args, out)
		}
	}
	says(account+" follows uma.", "follow", "uma")
	says(account+" follows uma.", "follow", "uma")
	says(account+" has asked to follow shy, who has not answered yet.", "follow", "@shy")
	if _, errOut := c.run(exitUsage, "", "unfollow", "uma", "--account", account); !strings.Contains(errOut, "--yes") {
		t.Errorf("got %q", errOut)
	}
	says(account+" does not follow uma.", "unfollow", "uma", "--yes")
	says(account+" does not follow uma.", "unfollow", "uma", "--yes")
	// This takes back the request.
	says(account+" does not follow shy.", "unfollow", "shy", "--yes")
	out, _ := c.run(exitOK, "", "follow", "shy", "--account", account, "--json")
	if got := decode[api.FollowChange](t, out).Profile; got == nil || got.Relation.Following || !got.Relation.Requested {
		t.Errorf("got %+v", got)
	}
	// The user accepts while mikao takes the request back.
	c.server.Before("following/requests/cancel", func() {
		shy := c.server.AddKey("shy")
		c.acceptAs(shy, "idali")
	})
	if _, errOut := c.run(exitRefused, "", "unfollow", "shy", "--account", account, "--yes"); !strings.Contains(errOut, "just accepted") {
		t.Errorf("got %q", errOut)
	}
	// The request is still there, so this must not look like a success.
	c.server.AddFollowRequest("ali", "far")
	c.server.Before("following/delete", func() {
		c.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	})
	c.run(exitFailure, "", "unfollow", "far", "--account", account, "--yes")
	c.server.Fail("users/show", misskeytest.FakeFailure{})
	c.server.Before("following/create", func() {
		c.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	})
	says("Done, but the profile could not be read to see the result.", "follow", "tom")
}

// acceptAs accepts a request to follow as Misskey's own pages do.
func (c *accountCLI) acceptAs(key, userID string) {
	c.t.Helper()
	r, err := http.NewRequestWithContext(c.t.Context(), http.MethodPost, c.server.URL+"/api/following/requests/accept", strings.NewReader(`{"userId":"`+userID+`"}`))
	if err != nil {
		c.t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+key)
	answer, err := http.DefaultClient.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := answer.Body.Close(); err != nil || answer.StatusCode != http.StatusNoContent {
		c.t.Errorf("accepting: got %d, %v", answer.StatusCode, err)
	}
}

func TestFollowRequestCommands(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	account := connection.Account
	for _, name := range []string{"bo", "cy", "di"} {
		c.server.AddFollowRequest(name, "ali")
	}
	out, errOut := c.run(exitOK, "", "follow-requests", "list", "--account", account, "--limit", "2")
	if out != "USER  NAME\n@di   seen by ali\n@cy   seen by ali\n" || !strings.Contains(errOut, "--after f") {
		t.Errorf("got %q and %q", out, errOut)
	}
	if out, _ := c.run(exitOK, "", "follow-requests", "accept", "bo", "--account", account); out != "accepted bo\n" {
		t.Errorf("got %q", out)
	}
	out, _ = c.run(exitOK, "", "follow-requests", "reject", "cy", "--account", account, "--json")
	if got := decode[api.AnsweredRequest](t, out); got.Acct != "cy" || got.Accepted {
		t.Errorf("got %+v", got)
	}
	out, _ = c.run(exitOK, "", "follow-requests", "list", "--account", account, "--json")
	if got := decode[api.Page[api.FollowRequest]](t, out).Items; len(got) != 1 || got[0].User.Username != "di" {
		t.Errorf("got %+v", got)
	}
	for _, answer := range []string{"accept", "reject"} {
		if _, errOut := c.run(exitNotFound, "", "follow-requests", answer, "bo", "--account", account); !strings.Contains(errOut, "does not ask") {
			t.Errorf("%s: got %q", answer, errOut)
		}
	}
}

func TestFollowCommandsFail(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.AddUsers(
		misskeytest.FakeUser{Username: "gone", Missing: true},
		misskeytest.FakeUser{Username: "far", Host: "remote.example", Missing: true},
		misskeytest.FakeUser{Username: "foe", More: map[string]any{"isBlocked": true}},
	)
	c.server.Fail("following/create", misskeytest.FakeFailure{})
	account := " --account " + connection.Account
	for _, test := range []struct {
		code int
		says string
		args string
	}{
		{exitUsage, "--account", "follow uma"},
		{exitUsage, "needs a command", "profile"},
		{exitUsage, "must be a name", "follow a@b@c" + account},
		{exitUsage, "itself", "follow ali" + account},
		{exitNotFound, "NO_SUCH_USER", "profile show gone" + account},
		{exitNotFound, "cannot find this user", "profile show far@remote.example" + account},
		{exitRefused, "blocks the account", "follow foe" + account},
		{exitUsage, "limit", "profile followers uma --limit 101" + account},
		{exitUsage, "after", "profile notes uma --after ../a" + account},
	} {
		if _, errOut := c.run(test.code, "", strings.Fields(test.args)...); !strings.Contains(errOut, test.says) {
			t.Errorf("%s: got %q, want %q", test.args, errOut, test.says)
		}
	}
	c.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 1800})
	if _, errOut := c.run(exitRefused, "", strings.Fields("follow uma"+account)...); !strings.Contains(errOut, "try again in 30m0s") {
		t.Errorf("got %q", errOut)
	}
	for _, code := range []string{"YOUR_ACCOUNT_SUSPENDED", "YOUR_ACCOUNT_MOVED"} {
		c.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusForbidden, Code: code})
		if _, errOut := c.run(exitRefused, "", strings.Fields("follow uma"+account)...); !strings.HasPrefix(errOut, "mikao: "+connection.Account+": ") {
			t.Errorf("%s: got %q", code, errOut)
		}
	}
	c.server.Fail("following/create", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	if _, errOut := c.run(exitUnknown, "", strings.Fields("follow uma"+account)...); !strings.Contains(errOut, "outcome unknown") {
		t.Errorf("got %q", errOut)
	}
}
