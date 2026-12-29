//go:build mastodon

package mastodon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/mastodontest"
)

// post makes a post with a text that no other one has.
func post(t *testing.T, c *Client, n NewStatus) Status {
	t.Helper()
	if n.Visibility == "" {
		n.Visibility = VisibilityUnlisted
	}
	return must(c.CreateStatus(t.Context(), n))(t)
}

func picture(t *testing.T) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

// sound returns seconds of silence as a WAV file, which Mastodon takes a
// moment to process.
func sound(seconds int) []byte {
	const rate = 8000
	size := uint32(seconds * rate)
	var b bytes.Buffer
	b.WriteString("RIFF")
	for _, part := range []any{
		36 + size, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate), uint16(1), uint16(8), []byte("data"), size,
		bytes.Repeat([]byte{128}, int(size)),
	} {
		_ = binary.Write(&b, binary.LittleEndian, part)
	}
	return b.Bytes()
}

func upload(t *testing.T, c *Client, name string, data []byte) (Media, bool) {
	t.Helper()
	m, ready, err := c.UploadMedia(t.Context(), NewMedia{Name: name, Description: "a \"b\"", Size: int64(len(data)), Content: bytes.NewReader(data)})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return m, ready
}

func TestMastodonPosting(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		carol, dave := in.Users[2], in.Users[3]
		client, daves := instanceClient(t, in, NewSecret(carol.Token)), instanceClient(t, in, NewSecret(dave.Token))
		mark := RandomSecret().Reveal()

		if p := must(client.Preferences(ctx))(t); p != (Preferences{VisibilityPublic, false, "en"}) {
			t.Errorf("got %+v", p)
		}
		first := post(t, client, NewStatus{Text: "@dave " + mark, SpoilerText: "careful", Visibility: VisibilityPrivate, Language: "de", Key: mark})
		if first.Visibility != VisibilityPrivate || first.SpoilerText != "careful" || first.Language != "de" || !first.Sensitive ||
			len(first.Mentions) != 1 || first.Mentions[0].ID != dave.ID {
			t.Errorf("got %+v", first)
		}
		// The same key never makes a second post. 4.7 fails, however.
		again, err := client.CreateStatus(ctx, NewStatus{Text: "other", Visibility: VisibilityPrivate, Key: mark})
		if !errors.Is(err, ErrOutcomeUnknown) && again.ID != first.ID {
			t.Errorf("the same key: got %+v, %v", again, err)
		}
		for _, s := range must(client.AccountStatuses(ctx, carol.ID, true, Paging{Limit: 40}))(t).Items {
			if s.ContentHTML == "<p>other</p>" {
				t.Errorf("the same key made %+v", s)
			}
		}

		reply := post(t, client, NewStatus{Text: mark, InReplyToID: first.ID})
		if reply.InReplyToID != first.ID || reply.Language != "en" || len(reply.Mentions) != 0 {
			t.Errorf("got %+v", reply)
		}
		quote := post(t, client, NewStatus{QuotedStatusID: reply.ID})
		if quote.Quote == nil || quote.Quote.State != "accepted" || quote.Quote.Status.ID != reply.ID {
			t.Errorf("got %+v", quote)
		}

		asked := post(t, client, NewStatus{Text: mark, Poll: &NewPoll{[]string{"a", "b", "c"}, true, 300}})
		poll := asked.Poll
		if poll == nil || !poll.Multiple || poll.ExpiresAt == nil || time.Until(*poll.ExpiresAt).Round(time.Minute) != 5*time.Minute {
			t.Fatalf("got %+v", poll)
		}
		if err := daves.Vote(ctx, poll.ID, []int{0, 2}); err != nil {
			t.Error(err)
		}
		checkError(t, daves.Vote(ctx, poll.ID, []int{1, 2}), ErrRefused)
		checkError(t, client.Vote(ctx, poll.ID, []int{1}), ErrRefused)
		if voted := must(daves.Status(ctx, asked.ID))(t).Poll; !slices.Equal(voted.OwnVotes, []int{0, 2}) {
			t.Errorf("got %+v", voted)
		}

		for range 2 {
			if s := must(daves.Favourite(ctx, reply.ID))(t); !s.Favourited || s.FavouritesCount != 1 {
				t.Errorf("got %+v", s)
			}
		}
		if s := must(daves.Unfavourite(ctx, reply.ID))(t); s.Favourited || s.FavouritesCount != 0 {
			t.Errorf("got %+v", s)
		}
		boost := must(daves.Reblog(ctx, reply.ID, VisibilityPrivate))(t)
		if boost.Visibility != VisibilityPrivate || boost.Reblog == nil || boost.Reblog.ID != reply.ID || !boost.Reblog.Reblogged {
			t.Errorf("got %+v", boost)
		}
		if again := must(daves.Reblog(ctx, reply.ID, VisibilityPublic))(t); again.ID != boost.ID || again.Visibility != VisibilityPrivate {
			t.Errorf("got %+v", again)
		}
		for range 2 {
			if s := must(daves.Unreblog(ctx, reply.ID))(t); s.ID != reply.ID || s.Reblogged {
				t.Errorf("got %+v", s)
			}
		}
		// For a moment, the server remembers the boost that was taken back.
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			boost, err = daves.Reblog(ctx, reply.ID, VisibilityPublic)
			if !errors.Is(err, ErrRefused) || time.Now().After(deadline) {
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := daves.DeleteStatus(ctx, boost.ID); err != nil {
			t.Error(err)
		}
		if s := must(daves.Status(ctx, reply.ID))(t); s.Reblogged {
			t.Errorf("got %+v", s)
		}
		checkError(t, daves.DeleteStatus(ctx, reply.ID), ErrNotFound)
		if err := client.DeleteStatus(ctx, reply.ID); err != nil {
			t.Error(err)
		}
		_, err = client.Status(ctx, reply.ID)
		checkError(t, err, ErrNotFound)
		for _, s := range []NewStatus{{Text: "a", InReplyToID: reply.ID}, {Text: "a", QuotedStatusID: reply.ID}} {
			s.Visibility = VisibilityUnlisted
			_, err := client.CreateStatus(ctx, s)
			checkError(t, err, ErrNotFound)
		}
		if found := must(client.Accounts(ctx, []string{dave.ID, "1"}))(t); len(found) != 1 || found[0].Acct != "dave" {
			t.Errorf("got %+v", found)
		}
	})
}

// mikao promises that a direct post goes to nobody else than whom its author
// has chosen. This is what it relies on, and Mastodon does not document it: if
// it fails with a new release, mikao must not support that.
func TestMastodonRefusesUnexpectedMentions(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		carol, dave := in.Users[2], in.Users[3]
		client := instanceClient(t, in, NewSecret(carol.Token))
		mark := RandomSecret().Reveal()
		for _, c := range []struct {
			text       string
			allowed    []string
			unexpected []string
		}{
			{"@dave @bob", []string{dave.ID}, []string{"bob"}},
			{"@dave", []string{}, []string{"dave"}},
			{"(@DAVE)@bob!", []string{}, []string{"dave", "bob"}},
			{"@carol", []string{}, []string{"carol"}},
		} {
			_, err := client.CreateStatus(ctx, NewStatus{Text: c.text + " " + mark, Visibility: VisibilityDirect, AllowedMentions: c.allowed})
			if e := checked(t, err, ErrRefused); !slices.Equal(e.Unexpected, c.unexpected) {
				t.Errorf("%q: got %q", c.text, e.Unexpected)
			}
		}
		for _, s := range must(client.AccountStatuses(ctx, carol.ID, true, Paging{}))(t).Items {
			if strings.Contains(s.ContentHTML, mark) {
				t.Errorf("posted all the same: %+v", s)
			}
		}
		made := post(t, client, NewStatus{Text: "@dave " + mark, Visibility: VisibilityDirect, AllowedMentions: []string{dave.ID}})
		if len(made.Mentions) != 1 || made.Mentions[0].ID != dave.ID || made.Visibility != VisibilityDirect {
			t.Errorf("got %+v", made)
		}
		_, err := instanceClient(t, in, NewSecret(in.Users[1].Token)).Status(ctx, made.ID)
		checkError(t, err, ErrNotFound)
	})
}

func TestMastodonFiles(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		client := instanceClient(t, in, NewSecret(in.Users[2].Token))
		image, ready := upload(t, client, "blob", picture(t))
		if !ready || image.Type != MediaImage || image.URL == "" || image.Description != "a \"b\"" {
			t.Errorf("got %+v, %v", image, ready)
		}
		if at, ok := MediaTime(image.ID); !ok || time.Since(at).Abs() > time.Minute {
			t.Errorf("uploaded at %v, says its id", at)
		}
		if m := must(client.DescribeMedia(ctx, image.ID, "c & d"))(t); m.Description != "c & d" {
			t.Errorf("got %+v", m)
		}

		audio, ready := upload(t, client, "a.wav", sound(30))
		if ready {
			t.Error("the server takes no time for a sound any more, so nothing here tries that")
		}
		_, err := client.CreateStatus(ctx, NewStatus{Text: "too early", Visibility: VisibilityUnlisted, MediaIDs: []string{audio.ID}})
		if err != nil {
			checkError(t, err, ErrRefused)
		} else if _, done, _ := client.Media(ctx, audio.ID); !done {
			t.Error("a post has a file that was not ready")
		}
		if err != nil {
			for deadline := time.Now().Add(time.Minute); !ready && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
				m, done, err := client.Media(ctx, audio.ID)
				if err != nil {
					t.Fatal(err)
				}
				audio, ready = m, done
			}
			if !ready || audio.Type != MediaAudio {
				t.Errorf("got %+v, %v", audio, ready)
			}
			_, err = client.CreateStatus(ctx, NewStatus{Text: "both", Visibility: VisibilityUnlisted, MediaIDs: []string{image.ID, audio.ID}})
			checkError(t, err, ErrRefused)
		}

		made := post(t, client, NewStatus{MediaIDs: []string{image.ID}, Sensitive: true})
		if len(made.Media) != 1 || made.Media[0].ID != image.ID || made.Media[0].Description != "c & d" || !made.Sensitive {
			t.Errorf("got %+v", made)
		}
		// It belongs to that post now, and to no other.
		_, _, err = client.Media(ctx, image.ID)
		checkError(t, err, ErrNotFound)
		_, err = client.DescribeMedia(ctx, image.ID, "x")
		checkError(t, err, ErrNotFound)
		_, err = client.CreateStatus(ctx, NewStatus{Text: "again", Visibility: VisibilityUnlisted, MediaIDs: []string{image.ID}})
		checkError(t, err, ErrRefused)

		_, _, err = client.UploadMedia(ctx, NewMedia{Name: "a.txt", Size: 5, Content: strings.NewReader("hello")})
		checkError(t, err, ErrRefused)
	})
}

// What a text counts differs only for addresses that few people write; see
// docs/design/05-misskey-access.md.
func TestMastodonCountsCharacters(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		client := instanceClient(t, in, NewSecret(in.Users[2].Token))
		for _, c := range lengthSamples(t) {
			for over := range 2 {
				text := c.Text + " " + strings.Repeat("x", 500-c.Length-1+over)
				_, err := client.CreateStatus(t.Context(), NewStatus{Text: text, Visibility: VisibilityDirect})
				if over == 0 && err != nil {
					t.Errorf("%q: with 500 characters got %v", c.Text, err)
				}
				if over == 1 && !errors.Is(err, ErrRefused) {
					t.Errorf("%q: with 501 characters got %v", c.Text, err)
				}
			}
		}
	})
}
