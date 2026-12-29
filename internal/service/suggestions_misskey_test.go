//go:build misskey

package service_test

import (
	"strings"
	"testing"
)

// Every token can search, whatever it was approved for.
func TestMisskeySuggestUsers(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		other := m.in.NewAccount(t)
		// Misskey does not suggest users who have never done anything.
		must(t, m.in.Call(t.Context(), other.Token, "notes/create", map[string]string{"text": "x"}, nil))
		c, err := m.connectKey(m.in.NewToken(t, m.account, "read:account", "write:notes"))
		must(t, err)
		begin := other.Username[:len(other.Username)-1]
		for _, text := range []string{"@" + begin, strings.ToUpper(begin), "@" + begin + "@" + m.host, "@" + begin + "@" + m.host[:4]} {
			got, err := m.SuggestUsers(t.Context(), m.actor, c.ID, text)
			must(t, err)
			if len(got) == 0 || got[0].ID != other.ID || got[0].Host != "" || got[0].AvatarURL == "" {
				t.Errorf("%s: got %+v", text, got)
			}
		}
		got, err := m.SuggestUsers(t.Context(), m.actor, c.ID, "@"+begin+"@nowhere.example")
		if err != nil || len(got) != 0 {
			t.Errorf("got %+v, %v", got, err)
		}
	})
}
