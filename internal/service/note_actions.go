package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"uuid"

	"mikao/internal/misskey"
)

// DeleteNote deletes a note that the account itself has written, for good.
func (s *Service) DeleteNote(ctx context.Context, actor Actor, id uuid.UUID, noteID string) error {
	return s.deleteNote(ctx, actor, id, noteID, false)
}

// TakeBackRenote deletes a renote of the account, by the id of the renote
// and not of the original. Quotes are notes of their own and stay.
func (s *Service) TakeBackRenote(ctx context.Context, actor Actor, id uuid.UUID, renoteID string) error {
	return s.deleteNote(ctx, actor, id, renoteID, true)
}

func (s *Service) deleteNote(ctx context.Context, actor Actor, id uuid.UUID, noteID string, renote bool) error {
	if err := checkNoteID("note", noteID); err != nil {
		return err
	}
	return s.useConnection(ctx, actor, id, ActionConnectionDeleteNote, func(ctx context.Context, a *activeAccount) error {
		// Misskey lets moderators delete the notes of others.
		n, err := a.Note(ctx, noteID)
		switch {
		case err != nil:
			return err
		case !a.isOwn(n):
			return ErrNotOwnNote
		case renote && !n.IsPureRenote():
			return &InputError{"note", "is not a renote"}
		}
		err = a.DeleteNote(ctx, noteID)
		if err == nil || errors.Is(err, misskey.ErrOutcomeUnknown) {
			a.changed(ctx)
		}
		return err
	})
}

var customReactionPattern = regexp.MustCompile(`^:([A-Za-z0-9_+-]{1,128})(@\.)?:$`)

// heart is what Misskey takes for a reaction that it does not accept.
const heart = "\u2764"

// parseReaction reads an emoji, or :name: for a custom one of the server,
// whose name it returns.
func parseReaction(text string) (reaction, custom string, err error) {
	if name := customReactionPattern.FindStringSubmatch(text); name != nil {
		return ":" + name[1] + ":", name[1], nil
	}
	if !IsEmoji(text) {
		return "", "", &InputError{"reaction", "must be an emoji, or :name: for one of the server"}
	}
	return text, "", nil
}

// IsEmoji reports whether a text can be an emoji of Unicode. Misskey decides
// that for good, and takes a heart for what is none.
func IsEmoji(text string) bool {
	const information = '\u2139' // An emoji that Unicode counts as a letter.
	return len(text) <= 64 && strings.ContainsFunc(text, func(r rune) bool { return r > unicode.MaxASCII }) &&
		!strings.ContainsFunc(text, func(r rune) bool {
			return unicode.IsLetter(r) && r != information || unicode.IsSpace(r) || r == unicode.ReplacementChar
		})
}

// usableFor reports whether Misskey takes the emoji as a reaction to a note. It
// would take a heart otherwise, also in place of an earlier reaction. Nobody
// but the server knows who has the role that a restricted one needs.
func (e Emoji) usableFor(n *misskey.Note) bool {
	switch {
	case e.Restricted:
		return false
	case e.Sensitive && strings.HasPrefix(n.ReactionAcceptance, "nonSensitiveOnly"):
		return false
	case e.LocalOnly:
		return n.User.Host == "" && (n.Renote == nil || n.Renote.User.Host == "")
	}
	return true
}

// React adds a reaction to a note, in place of the one that the account may
// have there: an emoji, or :name: for a custom one of the server. Misskey
// takes a heart instead if the note or a role does not allow it, which
// shows in the note that is returned. That is nil if it could not be read.
func (s *Service) React(ctx context.Context, actor Actor, id uuid.UUID, noteID, reaction string) (*misskey.Note, error) {
	reaction, custom, err := parseReaction(reaction)
	if err != nil {
		return nil, err
	}
	now, err := s.changeNote(ctx, actor, id, ActionConnectionReact, noteID, func(ctx context.Context, a *activeAccount) error {
		if custom != "" && a.lacksEmoji(ctx, custom) {
			return &InputError{"reaction", "is no emoji of this server"}
		}
		return unlessCode(a.React(ctx, noteID, reaction), "ALREADY_REACTED")
	}, func(n *misskey.Note) {
		if n.MyReaction != "" {
			return
		}
		// Misskey does not tell it in the first two seconds of a note.
		candidates := []string{reaction, strings.ReplaceAll(reaction, "\ufe0f", ""), heart}
		if custom != "" {
			candidates[0] = ":" + custom + "@.:"
		}
		for _, candidate := range candidates {
			if n.Reactions[candidate] > 0 {
				n.MyReaction = candidate
				return
			}
		}
	})
	if err == nil {
		s.rememberReaction(ctx, id, reaction, now)
	}
	return now, err
}

// Unreact takes back the reaction of the account to a note, if there is
// one. It returns the note like React.
func (s *Service) Unreact(ctx context.Context, actor Actor, id uuid.UUID, noteID string) (*misskey.Note, error) {
	return s.changeNote(ctx, actor, id, ActionConnectionUnreact, noteID, func(ctx context.Context, a *activeAccount) error {
		return unlessCode(a.Unreact(ctx, noteID), "NOT_REACTED")
	}, nil)
}

// Vote votes in the poll of a note, for the choice with this index. That
// cannot be taken back. If the poll allows several choices, each is a vote
// of its own. It returns the note like React.
func (s *Service) Vote(ctx context.Context, actor Actor, id uuid.UUID, noteID string, choice int) (*misskey.Note, error) {
	if choice < 0 || choice >= 1000 {
		return nil, &InputError{"choice", "does not exist"}
	}
	return s.changeNote(ctx, actor, id, ActionConnectionVote, noteID, func(ctx context.Context, a *activeAccount) error {
		return a.Vote(ctx, noteID, choice)
	}, nil)
}

// changeNote does something with a note and returns it as it is then. adjust
// may add what the server leaves out.
func (s *Service) changeNote(ctx context.Context, actor Actor, id uuid.UUID, action Action, noteID string, change func(context.Context, *activeAccount) error, adjust func(*misskey.Note)) (*misskey.Note, error) {
	if err := checkNoteID("note", noteID); err != nil {
		return nil, err
	}
	var now *misskey.Note
	err := s.useConnection(ctx, actor, id, action, func(ctx context.Context, a *activeAccount) error {
		if err := change(ctx, a); err != nil {
			return err
		}
		// It is done, whatever becomes of this.
		n, err := a.Note(ctx, noteID)
		if err != nil {
			return nil
		}
		if adjust != nil {
			adjust(&n)
		}
		now = a.presentable(ctx, n)
		return nil
	})
	return now, explainRefusal(err)
}

// unlessCode returns no error if Misskey refused only because everything is
// already as it was asked to be.
func unlessCode(err error, code string) error {
	var refused *misskey.Error
	if errors.As(err, &refused) && refused.Code == code {
		return nil
	}
	return err
}
