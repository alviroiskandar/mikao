//go:build misskey

package service_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/service"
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

func TestMisskeyHashtagNotes(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.in.NewToken(t, m.account, "read:account", "write:notes"))
		must(t, err)
		// Another name each time, as the notes of other runs stay.
		tag := "MikaoNotes" + strconv.FormatInt(time.Now().UnixNano(), 36)
		first := m.mustPost(c, public("first #"+tag)).ID
		m.mustPost(c, public("without"))
		last := m.mustPost(c, public("last #"+strings.ToLower(tag))).ID
		for _, step := range []struct {
			r    service.NotesRequest
			want []string
		}{
			{service.NotesRequest{}, []string{last, first}},
			{service.NotesRequest{Until: last}, []string{first}},
			{service.NotesRequest{Since: first}, []string{last}},
		} {
			page, err := m.ReadHashtag(t.Context(), m.actor, c.ID, tag, step.r)
			if must(t, err); !slices.Equal(noteIDs(page.Notes), step.want) {
				t.Errorf("%+v: got %v, want %v", step.r, noteIDs(page.Notes), step.want)
			}
		}
		page, err := m.ReadHashtag(t.Context(), m.actor, c.ID, tag+"unused", service.NotesRequest{})
		if must(t, err); len(page.Notes) != 0 {
			t.Errorf("got %v", noteIDs(page.Notes))
		}
	})
}
