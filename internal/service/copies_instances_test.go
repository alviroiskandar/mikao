//go:build mastodon

package service_test

import (
	"strings"
	"testing"

	"mikao/internal/config"
	"mikao/internal/mastodontest"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/service"
)

// The servers of the tests do not federate. So an imitation of Misskey has the
// copy, with the address that the real server gives the original.
func TestMastodonDeletingFromACopy(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		w := newWriting(t, in)
		fake := w.f.server
		guard, err := netguard.New(strings.TrimPrefix(w.line.url, "http://") + "," + fake.Host)
		must(t, err)
		w.guard = guard
		w.f.Service = w.process(w.f)
		other, err := w.f.Connect(t.Context(), w.as, w.owner.ID, fake.URL, config.NewSecret(fake.AddKey("ali")))
		must(t, err)
		made := w.mustPost(service.Post{Text: "the original"})
		uri := made.Note.URI
		if !strings.HasPrefix(uri, in.URL+"/") {
			t.Fatalf("the address is %q", uri)
		}
		// mikao reaches the server through the line, under another address.
		uri = w.line.url + strings.TrimPrefix(uri, in.URL)
		copied := fake.AddNotes(misskeytest.FakeNote{By: "carol", Host: "short.example", Text: "a copy", More: map[string]any{"uri": uri}})[0]
		original, err := w.f.FindOriginal(t.Context(), w.as, other.ID, copied)
		if err != nil || original.Connection.ID != w.c.ID || original.ID != made.ID || original.Note == nil || !strings.HasPrefix(*original.Note.Text, "the original") {
			t.Fatalf("from %q: got %+v, %v", uri, original, err)
		}
		note := []service.OwnNote{{ConnectionID: original.Connection.ID, ID: original.ID}}
		wantDeletions(t, "the original", must1(w.f.DeleteNotes(t.Context(), w.as, note)), service.NoteDeleted)
		wantDeletions(t, "again", must1(w.f.DeleteNotes(t.Context(), w.as, note)), service.NoteGone)
		w.wantMade("afterwards", "the original "+w.mark, 0)
	})
}
