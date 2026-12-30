//go:build misskey

package service_test

import (
	"testing"

	"mikao/internal/service"
)

func TestMisskeyReadReactions(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.in.NewToken(t, m.account, "read:account", "write:notes", "write:drive"))
		must(t, err)
		note := m.mustPost(c, public("who?"))
		custom := ":" + m.addEmoji(c) + "@.:"
		others := map[string]string{}
		for _, reaction := range []string{"👍", "👍", custom} {
			other := m.in.NewAccount(t)
			must(t, m.in.Call(t.Context(), other.Token, "notes/reactions/create", map[string]string{"noteId": note.ID, "reaction": reaction}, nil))
			others[other.ID] = reaction
		}
		for reaction, want := range map[string]int{"": 3, "👍": 2, custom: 1, "🎉": 0} {
			seen := map[string]bool{}
			for after := ""; ; {
				page, err := m.ReadReactions(t.Context(), m.actor, c.ID, note.ID, reaction, service.PageRequest{After: after, Limit: 1})
				must(t, err)
				for _, r := range page.Items {
					if seen[r.User.ID] || others[r.User.ID] != r.Type || reaction != "" && r.Type != reaction {
						t.Errorf("%q: got %+v", reaction, r)
					}
					seen[r.User.ID] = true
				}
				if after = page.Next; after == "" || len(seen) > want {
					break
				}
			}
			if len(seen) != want {
				t.Errorf("%q: got %d, want %d", reaction, len(seen), want)
			}
		}
		found, err := m.ReadNoteReactions(t.Context(), m.actor, c.ID, note.ID, custom, service.PageRequest{Limit: 30})
		must(t, err)
		// The note names the reaction as one asks for it.
		if found.Note.Reactions[custom] != 1 || len(found.Users.Items) != 1 {
			t.Errorf("got %+v", found)
		}
	})
}
