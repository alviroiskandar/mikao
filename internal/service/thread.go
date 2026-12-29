package service

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"uuid"

	"mikao/internal/misskey"
)

// What one look at a thread may cost. The note, its replies and what it
// replies to take one call each, and the replies to replies one for each
// reply that has any. All these notes must also fit into the time that
// rendering a page may take; web/test/notes.test.tsx checks that.
const (
	maxAncestors = 10
	maxReplies   = 20
	// Only this many replies come with their own, and with the first few
	// of them.
	maxNestedThreads = 5
	maxNestedReplies = 3
	// threadCalls is how many calls run at the same time.
	threadCalls = 4
)

// Thread is a note and what surrounds it.
type Thread struct {
	Note misskey.Note
	// Ancestors has the note that Note replies to last, the one which that
	// replies to before it, and so on. If there are very many, the
	// farthest are missing: the first then replies to another one.
	Ancestors []misskey.Note
	Replies   Replies
	// TooLong means that the server sends threads only as a whole, and this
	// one is too long for that: there is nothing but the note.
	TooLong bool
}

// Replies is a part of the replies to a note and its quotes, the oldest
// first.
type Replies struct {
	Items []Reply
	// Next asks for those after these. It is empty if there are none.
	Next string
}

// Reply is a reply to a note, or a quote of it.
type Reply struct {
	Note misskey.Note
	// Replies has those to this one, or is nil if they were not read.
	Replies *Replies
}

// ReadThread returns a note with what it replies to and the replies to it
// after the one given, or from the first on. A note that the account may
// not read is no error: it has IsHidden set.
func (s *Service) ReadThread(ctx context.Context, actor Actor, id uuid.UUID, noteID, after string) (Thread, error) {
	var t Thread
	err := s.useNote(ctx, actor, id, noteID, after, func(ctx context.Context, a *activeAccount) (err error) {
		t, err = a.Thread(ctx, noteID, after)
		if err != nil {
			return err
		}
		if err := a.checkAnswer(t); err != nil {
			return err
		}
		var c completion
		c.note(a, &t.Note)
		for i := range t.Ancestors {
			c.note(a, &t.Ancestors[i])
		}
		c.replies(a, &t.Replies)
		c.finish(ctx, a)
		return nil
	})
	if err != nil {
		return Thread{}, err
	}
	return t, nil
}

// ReadReplies returns the replies to a note after the one given, or from
// the first on, without the replies to them.
func (s *Service) ReadReplies(ctx context.Context, actor Actor, id uuid.UUID, noteID, after string) (Replies, error) {
	var found Replies
	err := s.useNote(ctx, actor, id, noteID, after, func(ctx context.Context, a *activeAccount) (err error) {
		found, err = a.Replies(ctx, noteID, after)
		if err != nil {
			return err
		}
		if err := a.checkAnswer(found); err != nil {
			return err
		}
		var c completion
		c.replies(a, &found)
		c.finish(ctx, a)
		return nil
	})
	if err != nil {
		return Replies{}, err
	}
	return found, nil
}

func (s *Service) useNote(ctx context.Context, actor Actor, id uuid.UUID, noteID, after string, use func(context.Context, *activeAccount) error) error {
	if err := checkNoteID("note", noteID); err != nil {
		return err
	}
	if after != "" {
		if err := checkNoteID("after", after); err != nil {
			return err
		}
	}
	return s.useConnection(ctx, actor, id, ActionConnectionReadNote, use)
}

// Thread makes up to three calls to the server, and one for each of up to
// maxNestedThreads replies that have replies.
func (m misskeyServer) Thread(ctx context.Context, noteID, after string) (Thread, error) {
	// A server may take long for each, so they do not wait for another where
	// they need not.
	var t Thread
	var noteErr, repliesErr error
	var reading sync.WaitGroup
	reading.Go(func() { t.Note, noteErr = m.Note(ctx, noteID) })
	reading.Go(func() { t.Replies, repliesErr = m.replies(ctx, noteID, after, maxReplies) })
	reading.Wait()
	if err := cmp.Or(noteErr, repliesErr); err != nil {
		return Thread{}, err
	}

	var ancestorsErr error
	if t.Note.ReplyID != "" {
		reading.Go(func() {
			var found misskey.Page[misskey.Note]
			found, ancestorsErr = m.NoteConversation(ctx, noteID, maxAncestors, 0)
			t.Ancestors = distinct(found.Items)
			slices.Reverse(t.Ancestors)
		})
	}
	nestedErr := m.nestedReplies(ctx, t.Replies.Items)
	reading.Wait()
	if err := cmp.Or(ancestorsErr, nestedErr); err != nil {
		return Thread{}, err
	}
	return t, nil
}

// Replies makes one call to the server.
func (m misskeyServer) Replies(ctx context.Context, noteID, after string) (Replies, error) {
	return m.replies(ctx, noteID, after, maxReplies)
}

func (m misskeyServer) replies(ctx context.Context, noteID, after string, limit int) (Replies, error) {
	if after == "" {
		// Misskey begins with the oldest only if there is a note to begin
		// after, and no id is less than this.
		after = "0"
	}
	answer, err := m.NoteChildren(ctx, noteID, misskey.Paging{SinceID: after, Limit: limit})
	if err != nil {
		return Replies{}, err
	}
	result := Replies{Items: []Reply{}}
	if len(answer.Items)+answer.Dropped >= limit {
		result.Next = answer.Last
	}
	for _, n := range distinct(answer.Items) {
		result.Items = append(result.Items, Reply{Note: n})
	}
	return result, nil
}

// nestedReplies reads the replies to replies. Where that fails, they stay
// unread, which a page can make up for. Its only error is that the key was
// refused.
func (m misskeyServer) nestedReplies(ctx context.Context, items []Reply) error {
	var (
		reading sync.WaitGroup
		mu      sync.Mutex
		refused error
		free    = make(chan struct{}, threadCalls)
		started int
	)
	for i := range items {
		if items[i].Note.RepliesCount <= 0 {
			items[i].Replies = &Replies{Items: []Reply{}}
			continue
		}
		if started++; started > maxNestedThreads {
			continue
		}
		reading.Go(func() {
			free <- struct{}{}
			defer func() { <-free }()
			found, err := m.replies(ctx, items[i].Note.ID, "", maxNestedReplies)
			if err == nil {
				items[i].Replies = &found
				return
			}
			if errors.Is(err, misskey.ErrKeyRefused) {
				mu.Lock()
				defer mu.Unlock()
				refused = err
			}
		})
	}
	reading.Wait()
	return refused
}

func (c *completion) replies(a *activeAccount, r *Replies) {
	for i := range r.Items {
		c.note(a, &r.Items[i].Note)
		if r.Items[i].Replies != nil {
			c.replies(a, r.Items[i].Replies)
		}
	}
}
