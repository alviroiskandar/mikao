package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"uuid"

	"mikao/internal/misskey"
)

// audience is to whom a reply or a quote may be shown.
type audience struct {
	visibilities []misskey.Visibility // the widest first
	localOnly    bool                 // it cannot leave the server
	why          string               // no other one is allowed; completes "visibility"
}

// fromWidest has all visibilities in their order.
var fromWidest = []misskey.Visibility{
	misskey.VisibilityPublic, misskey.VisibilityHome, misskey.VisibilityFollowers, misskey.VisibilitySpecified,
}

// audienceFor returns who may see a reply to a note, or a quote or renote
// of it: nobody who may not see the note. Misskey has the same rules, but
// changes the visibility of some notes without a word.
func (a *activeAccount) audienceFor(ctx context.Context, n misskey.Note, quote bool) (audience, error) {
	widest := slices.Index(fromWidest, n.Visibility)
	if widest < 0 { // Whatever it is, it may not be for everybody.
		widest = len(fromWidest) - 1
	}
	result := audience{visibilities: fromWidest[widest:], localOnly: n.LocalOnly, why: "cannot be wider than that of the other note"}
	switch {
	case n.IsHidden:
		return audience{}, ErrNoteHidden
	case n.IsPureRenote():
		return audience{}, &InputError{"note", "only passes on another one; take that one, " + n.RenoteID}
	case !quote && n.Channel != nil:
		public, err := a.publishesInChannels(ctx, n)
		if err != nil {
			return audience{}, err
		}
		if public {
			return audience{
				visibilities: fromWidest[:1], localOnly: true, why: "must be public, as everybody can read what is in a channel",
			}, nil
		}
	case quote && (fromWidest[widest] == misskey.VisibilitySpecified ||
		fromWidest[widest] == misskey.VisibilityFollowers && !a.isOwn(n)):
		return audience{}, ErrNotToPassOn
	}
	return result, nil
}

// publishesInChannels reports whether the server puts a reply to a note in a
// channel into the channel too. Misskey does, and makes the reply public
// whatever was asked for. What is in its channels stays on the server.
//
// Where notes cannot stay on their server, a reply is one like any other, and
// is not in the channel unless asked for.
func (a *activeAccount) publishesInChannels(ctx context.Context, n misskey.Note) (bool, error) {
	if n.LocalOnly {
		return true, nil
	}
	// The latest: a wrong answer would publish a direct note.
	local, err := a.LocalNotes(ctx, true)
	return local != LocalNotesLeave, err
}

// isOwn reports whether the account wrote a note.
func (a *activeAccount) isOwn(n misskey.Note) bool { return n.User.ID == a.connection.RemoteID }

// Limits is what a note may have on a server, as far as that is known.
type Limits struct {
	// TextLimit is how many characters the text may have, CWLimit how many
	// the content warning, and FileLimit how many bytes a file.
	TextLimit int
	CWLimit   int
	FileLimit int64
	// MaxFiles is how many files a note may have, and DescriptionLimit how
	// many characters the description of each.
	MaxFiles         int
	DescriptionLimit int
	// MaxChoices is how many choices a poll may have, and ChoiceLimit how
	// many characters each.
	MaxChoices  int
	ChoiceLimit int
}

// Composer is what somebody has to know to write a note.
type Composer struct {
	Limits
	LocalNotes LocalNotes
	Target     *Target
}

// Target is a note to reply to or to quote.
type Target struct {
	Note  misskey.Note
	Quote bool
	// Visibilities are those that a reply or a quote can have, the widest
	// first. There is at least one.
	Visibilities []misskey.Visibility
	// LocalOnly means that it stays on the server in any case. A reply to a
	// note in a channel is in the channel then, and only then.
	LocalOnly bool
	// Recipients are those who take part in what is replied to, but for
	// the account itself: they get a reply that is a direct note.
	Recipients []misskey.User
	// Omitted counts those that are not in Recipients, because they are
	// too many or gone.
	Omitted int
}

// maxParticipants is how many people a direct reply goes to by itself.
// Finding out each name can take a call to the server.
const maxParticipants = 20

// ReadComposer returns what is needed to write a note: a reply to the note
// with the id reply, a quote of quote, or something new if both are empty.
func (s *Service) ReadComposer(ctx context.Context, actor Actor, id uuid.UUID, reply, quote string) (Composer, error) {
	if reply != "" && quote != "" {
		return Composer{}, &InputError{"quote", "cannot be combined with a reply"}
	}
	for field, noteID := range map[string]string{"reply": reply, "quote": quote} {
		if noteID != "" {
			if err := checkNoteID(field, noteID); err != nil {
				return Composer{}, err
			}
		}
	}
	var c Composer
	err := s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) error {
		if !a.can().Write {
			return ErrNotSupported
		}
		var getting sync.WaitGroup
		defer getting.Wait()
		getting.Go(func() { c.Limits = a.Limits(ctx) })
		getting.Go(func() { c.LocalNotes = a.localNotes(ctx) })
		if reply+quote == "" {
			return nil
		}
		target, err := a.target(ctx, reply+quote, quote != "")
		c.Target = &target
		return err
	})
	if err != nil {
		return Composer{}, err
	}
	return c, nil
}

func (a *activeAccount) target(ctx context.Context, noteID string, quote bool) (Target, error) {
	n, err := a.Note(ctx, noteID)
	if err != nil {
		return Target{}, err
	}
	allowed, err := a.audienceFor(ctx, n, quote)
	if err != nil {
		return Target{}, err
	}
	t := Target{Quote: quote, Visibilities: allowed.visibilities, LocalOnly: allowed.localOnly, Recipients: []misskey.User{}}
	if !quote && (n.Channel == nil || !t.LocalOnly) { // In a channel it is for everybody.
		if !a.isOwn(n) {
			t.Recipients = append(t.Recipients, n.User)
		}
		if n.Visibility == misskey.VisibilitySpecified {
			if err := a.addParticipants(ctx, &t, n); err != nil {
				return Target{}, err
			}
		}
	}
	notes := []misskey.Note{n}
	if err := a.checkAnswer(t); err != nil {
		return Target{}, err
	}
	if err := a.checkAnswer(notes); err != nil {
		return Target{}, err
	}
	var c completion
	c.note(a, &notes[0])
	for i := range t.Recipients {
		c.user(&t.Recipients[i])
	}
	c.finish(ctx, a)
	t.Note = notes[0]
	return t, nil
}

// addParticipants adds those who got a direct note besides its author.
// Misskey itself would leave them out of a reply.
func (a *activeAccount) addParticipants(ctx context.Context, t *Target, n misskey.Note) error {
	var ids []string
	for _, id := range n.VisibleUserIDs {
		if id != n.User.ID && id != a.connection.RemoteID && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	t.Omitted = max(len(ids)-maxParticipants, 0)
	ids = ids[:len(ids)-t.Omitted]
	users, errs := make([]misskey.User, len(ids)), make([]error, len(ids))
	var asking sync.WaitGroup
	for i, id := range ids {
		asking.Go(func() {
			found, err := a.profile(ctx, id)
			users[i], errs[i] = found.User, err
		})
	}
	asking.Wait()
	for i, err := range errs {
		switch {
		case err == nil:
			t.Recipients = append(t.Recipients, users[i])
		case errors.Is(err, misskey.ErrNotFound):
			t.Omitted++
		default:
			// Without a name, nobody could check who gets the reply.
			return err
		}
	}
	return nil
}

// FindRecipient returns the user whom somebody names as @user@host, or
// without a host for one of the account's server.
func (s *Service) FindRecipient(ctx context.Context, actor Actor, id uuid.UUID, text string) (misskey.User, error) {
	text = strings.TrimSpace(text)
	if _, err := ParseUserName(text, ""); err != nil {
		return misskey.User{}, &InputError{"name", "must be like @user or @user@host"}
	}
	var user misskey.User
	err := s.useConnection(ctx, actor, id, ActionConnectionReadProfile, func(ctx context.Context, a *activeAccount) error {
		if !a.can().Write {
			return ErrNotSupported
		}
		name, err := ParseUserName(text, a.connection.Host)
		if err != nil {
			return err
		}
		found, err := a.profileNamed(ctx, name)
		if err != nil {
			return err
		}
		if !remoteIDPattern.MatchString(found.ID) {
			return fmt.Errorf("the server describes a user in an unknown way: %w", misskey.ErrNotMisskey)
		}
		user = found.User
		var c completion
		c.user(&user)
		c.finish(ctx, a)
		return nil
	})
	return user, err
}
