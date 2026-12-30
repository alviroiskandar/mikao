package service

import (
	"context"
	"sync"
	"unicode"
	"unicode/utf8"
	"uuid"

	"mikao/internal/misskey"
)

// maxReaction is far beyond the length of any real reaction, in bytes: the
// name of an emoji and of its server.
const maxReaction = 512

// NoteReactions is a note with a part of those who reacted to it.
type NoteReactions struct {
	Note  misskey.Note
	Users Page[misskey.NoteReaction]
}

func reactionsPaging(noteID, reaction string, r PageRequest) (misskey.Paging, error) {
	if err := checkNoteID("note", noteID); err != nil {
		return misskey.Paging{}, err
	}
	if len(reaction) > maxReaction || !utf8.ValidString(reaction) || hasControl(reaction) {
		return misskey.Paging{}, &InputError{"reaction", "must be a reaction as a note has it, such as an emoji or :name@host:"}
	}
	return usersPaging(r)
}

func hasControl(text string) bool {
	for _, r := range text {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// ReadReactions returns a part of those who reacted to a note, the latest
// first: with a reaction as the note names it, or with any if it is empty. There
// can be fewer than the note counts, as servers leave out some users.
//
// It makes one call to the server.
func (s *Service) ReadReactions(ctx context.Context, actor Actor, id uuid.UUID, noteID, reaction string, r PageRequest) (Page[misskey.NoteReaction], error) {
	paging, err := reactionsPaging(noteID, reaction, r)
	if err != nil {
		return Page[misskey.NoteReaction]{}, err
	}
	var page Page[misskey.NoteReaction]
	err = s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) (err error) {
		page, err = a.reactions(ctx, noteID, reaction, paging)
		return err
	})
	return page, err
}

// ReadNoteReactions is ReadReactions with the note. For a renote without a
// text, it is about the original, which is what one reacts to. It makes two calls
// to the server at once, or three for a renote.
//
// Nobody is returned for a note that the account may not see: some servers
// would tell them.
func (s *Service) ReadNoteReactions(ctx context.Context, actor Actor, id uuid.UUID, noteID, reaction string, r PageRequest) (NoteReactions, error) {
	paging, err := reactionsPaging(noteID, reaction, r)
	if err != nil {
		return NoteReactions{}, err
	}
	var found NoteReactions
	err = s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) error {
		var asking sync.WaitGroup
		var noteErr, usersErr error
		asking.Go(func() { found.Note, noteErr = a.Note(ctx, noteID) })
		asking.Go(func() { found.Users, usersErr = a.reactions(ctx, noteID, reaction, paging) })
		asking.Wait()
		if noteErr != nil {
			return noteErr
		}
		if original := found.Note.Renote; found.Note.IsPureRenote() && original != nil {
			found.Note = *original
			found.Users, usersErr = a.reactions(ctx, original.ID, reaction, paging)
		}
		if found.Note.IsHidden {
			found.Users, usersErr = Page[misskey.NoteReaction]{Items: []misskey.NoteReaction{}}, nil
		}
		if usersErr != nil {
			return usersErr
		}
		notes := []misskey.Note{found.Note}
		if err := a.complete(ctx, notes); err != nil {
			return err
		}
		found.Note = notes[0]
		return nil
	})
	if err != nil {
		return NoteReactions{}, err
	}
	return found, nil
}

func (a *activeAccount) reactions(ctx context.Context, noteID, reaction string, paging misskey.Paging) (Page[misskey.NoteReaction], error) {
	answer, err := a.NoteReactions(ctx, noteID, reaction, paging)
	if err != nil {
		return Page[misskey.NoteReaction]{}, err
	}
	if err := a.checkAnswer(answer.Items); err != nil {
		return Page[misskey.NoteReaction]{}, err
	}
	page := Page[misskey.NoteReaction]{Items: append([]misskey.NoteReaction{}, answer.Items...), Next: nextOf(answer, paging)}
	var c completion
	for i := range page.Items {
		c.user(&page.Items[i].User)
	}
	c.finish(ctx, a)
	return page, nil
}
