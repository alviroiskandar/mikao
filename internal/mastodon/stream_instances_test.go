//go:build mastodon

package mastodon

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"mikao/internal/mastodontest"
)

// What the design relies on: which streams have what, and for whom.
func TestMastodonStream(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		ctx := t.Context()
		carol, dave := in.Users[2], in.Users[3]
		client, daves := instanceClient(t, in, NewSecret(carol.Token)), instanceClient(t, in, NewSecret(dave.Token))
		about := must(client.Instance(ctx))(t)
		s, err := client.OpenStream(ctx, about.Configuration.URLs.Streaming)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		heard := make(chan StreamMessage, 100)
		go func() {
			defer close(heard)
			for {
				m, err := s.Read(ctx)
				if err != nil {
					return
				}
				heard <- m
			}
		}()
		for _, name := range []string{StreamUser, StreamPublic, StreamPublicLocal} {
			if err := s.Subscribe(ctx, name); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Ping(ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		// wait returns the first message that is about a post, by the streams.
		wait := func(kind StreamKind, id string, streams ...string) map[string]StreamMessage {
			t.Helper()
			found, end := map[string]StreamMessage{}, time.After(20*time.Second)
			for len(found) < len(streams) {
				select {
				case m, ok := <-heard:
					if !ok {
						t.Fatal("the stream has ended")
					}
					if m.Kind == kind && slices.Contains(streams, m.Stream) && (m.StatusID == id || m.Status != nil && m.Status.ID == id ||
						m.Notification != nil && m.Notification.Status != nil && m.Notification.Status.ID == id) {
						found[m.Stream] = m
					}
				case <-end:
					t.Fatalf("kind %d of %s: got %v, want %v", kind, id, found, streams)
				}
			}
			return found
		}

		mark := RandomSecret().Reveal()
		mine := post(t, client, NewStatus{Text: mark, Visibility: VisibilityPublic})
		got := wait(StreamPosted, mine.ID, StreamUser, StreamPublic, StreamPublicLocal)
		if a := got[StreamUser].Status.QuoteApproval; a == nil || a.CurrentUser != "automatic" {
			t.Errorf("for the account: got %+v", a)
		}
		if a := got[StreamPublic].Status.QuoteApproval; a == nil || a.CurrentUser != "denied" || len(a.Automatic) != 1 || a.Automatic[0] != "public" {
			t.Errorf("for nobody: got %+v", a)
		}
		if err := in.Call(ctx, carol.Token, http.MethodPut, "/api/v1/statuses/"+mine.ID, map[string]any{"status": mark + " edited"}, nil); err != nil {
			t.Fatal(err)
		}
		if s := wait(StreamEdited, mine.ID, StreamUser, StreamPublic)[StreamUser].Status; s.EditedAt == nil {
			t.Errorf("got %+v", s)
		}
		answer := post(t, daves, NewStatus{Text: "@carol " + mark, InReplyToID: mine.ID})
		if n := wait(StreamNotified, answer.ID, StreamUser)[StreamUser].Notification; n.Type != "mention" || n.Account == nil {
			t.Errorf("got %+v", n)
		}
		if err := errors.Join(client.DeleteStatus(ctx, mine.ID), daves.DeleteStatus(ctx, answer.ID)); err != nil {
			t.Fatal(err)
		}
		wait(StreamDeleted, mine.ID, StreamUser, StreamPublic, StreamPublicLocal)

		// Whatever it lacks, the server says so at once.
		_, err = instanceClient(t, in, NewSecret("wrong")).OpenStream(ctx, about.Configuration.URLs.Streaming)
		var refused *Error
		if !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized {
			t.Errorf("a wrong token: got %v", err)
		}
		token, err := in.NewToken(ctx, "carol", "read:accounts")
		if err != nil {
			t.Fatal(err)
		}
		narrow, err := instanceClient(t, in, NewSecret(token)).OpenStream(ctx, about.Configuration.URLs.Streaming)
		if err != nil {
			t.Fatal(err)
		}
		defer narrow.Close()
		if err := narrow.Subscribe(ctx, StreamUser); err != nil {
			t.Fatal(err)
		}
		if _, err := narrow.Read(ctx); !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized {
			t.Errorf("a token that is not for it: got %v", err)
		}
	})
}
