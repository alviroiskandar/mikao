//go:build misskey

package service_test

import (
	"testing"

	"mikao/internal/service"
)

// Who finds a note by searching is chosen in the settings of the account, where
// the server has that.
func TestMisskeySearchability(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		has := m.in.TakesWithNotes(t, "searchableBy")
		searchable := func(id string) string {
			t.Helper()
			var note struct{ SearchableBy string }
			must(t, m.in.Call(t.Context(), m.account.Token, "notes/show", map[string]string{"noteId": id}, &note))
			return note.SearchableBy
		}
		check := func(what, want string) {
			t.Helper()
			note := m.mustPost(c, public(what))
			renote, err := m.Renote(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), note.ID, "")
			must(t, err)
			for _, id := range []string{note.ID, renote.ID} {
				if got := searchable(id); got != want {
					t.Errorf("%s: got %q, want %q", what, got, want)
				}
			}
		}
		if !has {
			check("no such thing", "")
			return
		}
		check("not chosen", "private")
		for _, setting := range []string{"public", "followersAndReacted", "reactedOnly", "private"} {
			must(t, m.in.Call(t.Context(), m.account.NativeToken, "i/update", map[string]string{"searchableBy": setting}, nil))
			check("chosen "+setting, setting)
		}
	})
}
