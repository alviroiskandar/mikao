//go:build misskey

package service_test

import (
	"context"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/service"
)

// nextOf waits for an event of a kind.
func nextOf(t *testing.T, st *service.Stream, kind service.StreamEventKind) service.StreamEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for {
		e, err := st.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for an event of the kind %d: %v", kind, err)
		}
		if e.Kind == kind {
			return e
		}
	}
}

func TestMisskeyStreams(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		t.Cleanup(m.CloseStreams)
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		st, err := m.OpenStream(t.Context(), m.actor, c.ID, service.ActionConnectionReadTimeline, nil)
		must(t, err)
		defer st.Close()
		if e := nextOf(t, st, service.StreamUnread); e.FollowRequests {
			t.Errorf("got %+v", e)
		}
		must(t, st.Follow(service.TimelineHome))
		for nextOf(t, st, service.StreamLive).Timeline != service.TimelineHome {
			continue
		}
		id := m.post(map[string]any{"text": "Hello"})
		if e := nextOf(t, st, service.StreamNote); e.Note.ID != id || api.NewNote(*e.Note).URL == "" {
			t.Errorf("got %+v", e.Note)
		}

		must(t, st.Watch(id))
		time.Sleep(time.Second) // Nothing confirms this.
		_, err = m.React(t.Context(), m.actor, c.ID, id, "\U0001f44d")
		must(t, err)
		e := nextOf(t, st, service.StreamNoteChanged)
		if note := api.NewNote(*e.Note); len(note.Reactions) != 1 || !note.Reactions[0].Mine || note.Reactions[0].Count != 1 {
			t.Errorf("got %+v", note.Reactions)
		}
		must(t, m.DeleteNote(t.Context(), m.actor, c.ID, id))
		if e := nextOf(t, st, service.StreamNoteDeleted); e.NoteID != id {
			t.Errorf("got %+v", e)
		}

		// Misskey tells of a request, but not that it was rejected.
		other := m.in.NewAccount(t)
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "i/update", map[string]bool{"isLocked": true}, nil))
		must(t, m.in.Call(t.Context(), other.NativeToken, "following/create", map[string]string{"userId": m.account.ID}, nil))
		for !nextOf(t, st, service.StreamUnread).FollowRequests {
			continue
		}
		must(t, m.RejectFollowRequest(t.Context(), m.actor, c.ID, service.UserRef{ID: other.ID}))
		for nextOf(t, st, service.StreamUnread).FollowRequests {
			continue
		}

		// 2026.9.0 does not close the stream of a key that ends.
		_, err = m.DisableConnection(t.Context(), m.actor, c.ID)
		must(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		for err == nil {
			_, err = st.Next(ctx)
		}
		wantError(t, "disabled", err, service.ErrDisabled)
	})
}

// An edited note shows as it is now.
func TestMisskeyStreamedEdit(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		if !m.in.Has(t, "notes/edit") {
			t.Skip("notes cannot be edited on the server")
		}
		t.Cleanup(m.CloseStreams)
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		id := m.post(map[string]any{"text": "before"})
		st, err := m.OpenStream(t.Context(), m.actor, c.ID, service.ActionConnectionReadTimeline, nil)
		must(t, err)
		defer st.Close()
		nextOf(t, st, service.StreamUnread)
		must(t, st.Watch(id))
		time.Sleep(time.Second) // Nothing confirms that the note is watched.
		must(t, m.in.Call(t.Context(), m.account.Token, "notes/edit", map[string]string{"editId": id, "text": "after"}, nil))
		if note := api.NewNote(*nextOf(t, st, service.StreamNoteChanged).Note); note.ID != id || note.Text != "after" {
			t.Errorf("got %+v", note)
		}
	})
}
