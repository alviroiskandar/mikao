//go:build misskey

package misskey

import (
	"context"
	"errors"
	"testing"
	"time"

	"mikao/internal/misskeytest"
)

// openStream opens a stream with these channels, and returns what comes
// through it.
func (a account) openStream(t *testing.T, channels ...string) (*Stream, func(what string, wanted func(StreamMessage) bool) StreamMessage) {
	t.Helper()
	s := must(a.OpenStream(t.Context()))(t)
	t.Cleanup(s.Close)
	next := func(what string, wanted func(StreamMessage) bool) StreamMessage {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		for {
			m, err := s.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %s: %v", what, err)
			}
			if wanted(m) {
				return m
			}
		}
	}
	for _, channel := range channels {
		check(t, s.Connect(t.Context(), channel, channel))
		next(channel, func(m StreamMessage) bool { return m.Kind == StreamConnected && m.ID == channel })
	}
	return s, next
}

func ofKind(kind StreamKind) func(StreamMessage) bool {
	return func(m StreamMessage) bool { return m.Kind == kind }
}

func TestMisskeyStream(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		reader, author := newAccount(t, in), newAccount(t, in)
		check(t, in.Call(t.Context(), reader.NativeToken, "following/create", map[string]string{"userId": author.ID}, nil))
		s, next := reader.openStream(t, ChannelMain, ChannelHomeTimeline, ChannelLocalTimeline, ChannelSocialTimeline, ChannelGlobalTimeline)
		// Misskey learns of the new relation within ten seconds.
		time.Sleep(11 * time.Second)

		text := "Hello"
		note := author.post(t, NewNote{Text: text, Poll: &NewPoll{Choices: []string{"a", "b"}}})
		channels := map[string]bool{}
		for range 4 {
			m := next("the note", func(m StreamMessage) bool { return m.Kind == StreamNote && m.Note.ID == note.ID })
			channels[m.ID] = true
			if m.Note.Text == nil || *m.Note.Text != text || m.Note.Poll == nil || m.Note.User.ID != author.ID {
				t.Errorf("%s: got %+v", m.ID, m.Note)
			}
		}
		if len(channels) != 4 {
			t.Errorf("only %v have the note", channels)
		}

		check(t, s.WatchNote(t.Context(), note.ID))
		changed := func(m StreamMessage) bool { return m.Kind == StreamNoteChanged && m.NoteID == note.ID }
		// Nothing confirms the wish.
		time.Sleep(time.Second)
		check(t, author.React(t.Context(), note.ID, "\U0001f44d"))
		next("the reaction", changed)
		check(t, author.Unreact(t.Context(), note.ID))
		next("the end of the reaction", changed)
		check(t, author.Vote(t.Context(), note.ID, 1))
		next("the vote", changed)
		check(t, author.DeleteNote(t.Context(), note.ID))
		next("the deletion", func(m StreamMessage) bool { return m.Kind == StreamNoteDeleted && m.NoteID == note.ID })

		mention := author.post(t, NewNote{Text: "Hello @" + reader.Username})
		m := next("the notification", ofKind(StreamNotification))
		if m.Notification.Type != NotificationMention || m.Notification.Note == nil || m.Notification.Note.ID != mention.ID {
			t.Errorf("got %+v", m.Notification)
		}
		check(t, reader.MarkNotificationsRead(t.Context()))
		next("that all are read", ofKind(StreamAllRead))

		check(t, in.Call(t.Context(), reader.NativeToken, "i/update", map[string]bool{"isLocked": true, "autoAcceptFollowed": false}, nil))
		check(t, in.Call(t.Context(), author.NativeToken, "following/create", map[string]string{"userId": reader.ID}, nil))
		next("the request", func(m StreamMessage) bool {
			return m.Kind == StreamAccount && m.FollowRequests != nil && *m.FollowRequests
		})

		// Pongs are read along with messages.
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		go func() {
			for {
				if _, err := s.Read(ctx); err != nil {
					return
				}
			}
		}()
		check(t, s.Ping(ctx))
	})
}

// A revoked key does not end the stream on every server, so mikao does that
// itself.
func TestMisskeyStreamOfRevokedKey(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		a := newAccount(t, in)
		s, _ := a.openStream(t, ChannelMain)
		in.Revoke(t, a.Account, a.Token)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		// The notification of the new token may still be on its way.
		var err error
		for err == nil {
			_, err = s.Read(ctx)
		}
		if !StreamRefused(err) && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the open stream: got %v", err)
		}
		_, err = a.OpenStream(t.Context())
		if !StreamRefused(err) {
			t.Errorf("a new stream: got %v", err)
		}
		checkError(t, err, ErrUnavailable)
	})
}

// An open stream makes an account look online to others, unlike calls.
func TestMisskeyStreamShowsAsOnline(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		a, other := newAccount(t, in), newAccount(t, in)
		// Some servers hide it unless an account wants it to show.
		check(t, in.Call(t.Context(), a.NativeToken, "i/update", map[string]bool{"hideOnlineStatus": false}, nil))
		status := func() string {
			var user struct {
				OnlineStatus string `json:"onlineStatus"`
			}
			check(t, in.Call(t.Context(), other.Token, "users/show", map[string]string{"userId": a.ID}, &user))
			return user.OnlineStatus
		}
		must(a.Me(t.Context()))(t)
		if got := status(); got != "unknown" {
			t.Errorf("after a call: %s", got)
		}
		a.openStream(t, ChannelMain)
		eventually(t, "the account looks online", func() bool { return status() == "online" })
	})
}

// What a stream sends was not checked for this reader, so mikao asks for the
// note again. The answer to that is checked.
func TestMisskeyStreamedReplies(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		reader, author := newAccount(t, in), newAccount(t, in)
		hidden := author.post(t, NewNote{Text: "not for everybody"})
		time.Sleep(2 * time.Second)
		check(t, in.Call(t.Context(), author.NativeToken, "i/update", map[string]int{"makeNotesHiddenBefore": -1}, nil))
		if me := must(reader.UserByID(t.Context(), author.ID))(t); me.HidesNotes == nil {
			t.Skip("nobody can hide older notes on the server")
		}
		_, next := reader.openStream(t, ChannelLocalTimeline)
		reply := author.post(t, NewNote{Text: "but this", ReplyID: hidden.ID})
		m := next("the reply", func(m StreamMessage) bool { return m.Kind == StreamNote && m.Note.ID == reply.ID })
		if !m.Note.IsUnchecked() {
			t.Fatalf("got %+v", m.Note)
		}
		t.Logf("%s: the stream hides it: %v", in.Name, m.Note.Reply.IsHidden)
		read := must(reader.Note(t.Context(), reply.ID))(t)
		if read.Reply == nil || !read.Reply.IsHidden || read.Reply.Text != nil {
			t.Errorf("a call has %+v", read.Reply)
		}
	})
}
