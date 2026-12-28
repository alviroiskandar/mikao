package service

import (
	"context"
	"fmt"
	"uuid"

	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// LocalNotes says whether a server can keep a note to itself. Some do not
// know that wish, and send the note to other servers without a word.
type LocalNotes string

// The answers. LocalNotesUnsure means that the server does not say.
const (
	LocalNotesKept   LocalNotes = "kept"
	LocalNotesLeave  LocalNotes = "leave"
	LocalNotesUnsure LocalNotes = "unsure"
)

// Values returns the answers as text, for the TypeScript of the pages.
func (LocalNotes) Values() []string {
	return []string{string(LocalNotesKept), string(LocalNotesLeave), string(LocalNotesUnsure)}
}

// LocalNotes finds it out from what the server takes with a new note.
func (m misskeyServer) LocalNotes(ctx context.Context, latest bool) (LocalNotes, error) {
	switch takes, err := m.parameters(ctx, latest); {
	case err != nil:
		return LocalNotesUnsure, err
	case !takes.Known:
		return LocalNotesUnsure, nil
	case takes.LocalOnly:
		return LocalNotesKept, nil
	}
	return LocalNotesLeave, nil
}

// checkLocal must come before a note is sent, right before if possible. It
// refuses one that is to stay on the server unless the server has just said
// that it keeps such notes: it can have been replaced by another version a
// minute ago. Other notes cost no call.
func (a *activeAccount) checkLocal(ctx context.Context, n misskey.NewNote) error {
	if !n.LocalOnly {
		return nil
	}
	switch local, err := a.LocalNotes(ctx, true); {
	case err != nil:
		return fmt.Errorf("ask whether the server keeps a note to itself, before it is sent: %w", err)
	case local == LocalNotesLeave:
		return ErrLocalNotesLeave
	case local != LocalNotesKept:
		return ErrLocalNotesUnsure
	}
	return nil
}

// localNotes is LocalNotes for a page, which should not wait long.
func (a *activeAccount) localNotes(ctx context.Context) LocalNotes {
	ctx, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	local, err := a.LocalNotes(ctx, false)
	if err != nil {
		return LocalNotesUnsure // The cache has logged it.
	}
	return local
}

func (s *Service) loadParameters(ctx context.Context, server netguard.Origin) (misskey.NoteParameters, error) {
	parameters, err := s.describing(server).NoteParameters(ctx)
	return parameters, anonymousError(err)
}

// latestParameters asks the server. It does not wait for the calls that
// internal/cache makes for others, as somebody waits for their note.
func (s *Service) latestParameters(ctx context.Context, ownerID uuid.UUID, server netguard.Origin) (misskey.NoteParameters, error) {
	ctx, cancel := context.WithTimeout(ctx, newServerWait)
	defer cancel()
	parameters, err := s.clientFor(ownerID, server, misskey.Key{}).NoteParameters(ctx)
	if err != nil {
		return misskey.NoteParameters{}, anonymousError(err)
	}
	s.parameters.Set(ownerID, server, parameters)
	return parameters, nil
}
