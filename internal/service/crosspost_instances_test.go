//go:build mastodon

package service_test

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"mikao/internal/config"
	"mikao/internal/mastodontest"
	"mikao/internal/netguard"
	"mikao/internal/service"
)

// An account on a real Mastodon server posts together with one on an imitation of
// Misskey; TestMisskeyCrossPost has the real ones.
func TestMastodonCrossPost(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		w := newWriting(t, in)
		fake := w.f.server
		guard, err := netguard.New(strings.TrimPrefix(w.line.url, "http://") + "," + fake.Host)
		must(t, err)
		w.guard = guard
		w.f.Service = w.process(w.f)
		other, err := w.f.Connect(t.Context(), w.as, w.owner.ID, fake.URL, config.NewSecret(fake.AddKey("ali")))
		must(t, err)
		texts := func(want string) (found int) {
			t.Helper()
			page, err := w.f.ReadUserNotes(t.Context(), w.as, other.ID, service.UserRef{ID: other.RemoteID}, false, service.NotesRequest{})
			must(t, err)
			for _, n := range page.Notes {
				if *n.Text == want {
					found++
				}
			}
			return found
		}
		file := func(c service.Connection) service.ScheduledFile {
			t.Helper()
			var picture bytes.Buffer
			must(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))))
			marks := !c.Abilities().SensitiveNotes
			uploaded, err := w.f.UploadFile(t.Context(), w.as, c.ID, service.NewFile{Name: "a.png", Size: int64(picture.Len()), Content: &picture, Sensitive: marks})
			must(t, err)
			stored := service.ScheduledFileOf(uploaded)
			stored.Sensitive = true
			return stored
		}

		p := cross(service.Post{Text: "together " + w.mark, Visibility: "home"}, other, w.c)
		p.Targets[0].Files, p.Targets[1].Files = []service.ScheduledFile{file(other)}, []service.ScheduledFile{file(w.c)}
		for range 2 {
			wantOutcomes(t, "together", must1(w.f.CrossPost(t.Context(), w.as, p)), posted, posted)
		}
		made := w.made(p.Post.Text)
		if len(made) != 1 || made[0].Visibility != "unlisted" || !made[0].Sensitive || len(made[0].Media) != 1 || texts(p.Post.Text) != 1 {
			t.Errorf("got %+v, and %d on the other server", made, texts(p.Post.Text))
		}

		// The answer of one gets lost.
		p = cross(service.Post{Text: "lost " + w.mark, Visibility: "home"}, other, w.c)
		w.line.cut.Store(true)
		wantOutcomes(t, "lost", must1(w.f.CrossPost(t.Context(), w.as, p)), posted, unknown)
		w.line.cut.Store(false)
		wantOutcomes(t, "lost, again", must1(w.f.CrossPost(t.Context(), w.as, p)), posted, unknown)
		w.wantMade("lost", p.Post.Text, 1)

		p = cross(service.Post{Text: "later " + w.mark, Visibility: "home"}, other, w.c)
		results := must1(w.f.CrossSchedule(t.Context(), w.as, inAnHour(), p))
		wantOutcomes(t, "later", results, planed, planed)
		plan := &planned{connected: w.f, owner: w.owner, actor: w.as, c: w.c}
		for _, r := range results {
			plan.moveTo(*r.Scheduled, time.Second)
		}
		runScheduler(t, w.f.Service)
		runScheduler(t, w.process(w.f))
		for _, r := range results {
			plan.wait("a post", *r.Scheduled, service.ScheduledPosted)
		}
		w.wantMade("later", p.Post.Text, 1)
		if n := texts(p.Post.Text); n != 1 {
			t.Errorf("%d on the other server", n)
		}
	})
}
