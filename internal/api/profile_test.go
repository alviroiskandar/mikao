package api

import (
	"encoding/json"
	"strings"
	"testing"

	"mikao/internal/misskey"
	"mikao/internal/service"
)

func TestHiddenCounts(t *testing.T) {
	yes, no := true, false
	for name, test := range map[string]struct {
		visibility string
		following  *bool
		self       bool
		count      int
		hidden     bool
	}{
		"public":               {"public", &no, false, 0, false},
		"unknown":              {"", &no, false, 0, false},
		"private":              {"private", &yes, false, 0, true},
		"for followers":        {"followers", &no, false, 0, true},
		"to a follower":        {"followers", &yes, false, 0, false},
		"one's own":            {"private", nil, true, 0, false},
		"seen by a moderator":  {"private", &no, false, 3, false},
		"nonsense of a server": {"public", &no, false, -3, false},
	} {
		p := NewProfile(service.Profile{Self: test.self, User: misskey.UserDetail{
			FollowersCount: test.count, FollowersVisibility: test.visibility, FollowingVisibility: "public", IsFollowing: test.following,
		}})
		if hidden := p.FollowersCount == nil; hidden != test.hidden || !hidden && *p.FollowersCount != max(test.count, 0) {
			t.Errorf("%s: got %v", name, p.FollowersCount)
		}
		if p.FollowingCount == nil {
			t.Errorf("%s: the other list is hidden", name)
		}
	}
}

// An empty profile has no null where a page expects a list.
func TestEmptyProfile(t *testing.T) {
	text, err := json.Marshal(NewProfile(service.Profile{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"fields":[]`, `"emojis":{}`, `"createdAt":null`, `"relation":null`, `"moved":false`} {
		if !strings.Contains(string(text), want) {
			t.Errorf("%s is missing in %s", want, text)
		}
	}
}
