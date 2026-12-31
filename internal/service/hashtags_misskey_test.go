//go:build misskey

package service_test

import (
	"slices"
	"testing"
	"time"

	"mikao/internal/misskey"
)

func TestMisskeyPopularHashtags(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.in.NewToken(t, m.account, "read:account", "write:notes"))
		must(t, err)
		m.mustPost(c, public("#mikaotag"))
		// The server counts it after it has answered. An answer without it would
		// stay in the cache of mikao, so the test asks the server itself.
		var names []misskey.Hashtag
		has := func(tag misskey.Hashtag) bool { return tag.Name == "mikaotag" && tag.Users > 0 }
		for range 60 {
			must(t, m.in.Call(t.Context(), m.account.Token, "hashtags/trend", struct{}{}, &names))
			if slices.ContainsFunc(names, has) {
				break
			}
			time.Sleep(time.Second / 2)
		}
		got, err := m.PopularHashtags(t.Context(), m.actor, c.ID)
		if must(t, err); !slices.ContainsFunc(got, has) {
			t.Errorf("got %+v, and the server says %+v", got, names)
		}
	})
}
