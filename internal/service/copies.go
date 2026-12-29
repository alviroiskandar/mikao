package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"uuid"

	"mikao/internal/db"
	"mikao/internal/misskey"
)

// A note that one account of a user has written stands on the pages of the
// others as a copy, which their servers got from its server. It is the user's
// own there as well: these operations find the original, and delete it as the
// account that wrote it.

// deletingLimit is how long deleting notes may take. It is less than the web
// server gives an operation, so that there is an answer in any case.
const deletingLimit = 25 * time.Second

// copiesWait is how long the question what to delete waits for the servers of
// the other accounts. One that is down must not keep the rest from going.
const copiesWait = 8 * time.Second

// NoteCopy is a note that an account of the user has written.
type NoteCopy struct {
	Connection Connection
	// ID is that of the note on the server of the account.
	ID string
	// Note is as that server has it, or nil if it cannot be shown.
	Note *misskey.Note
	// Err is why it could not be read, for one of FindCopies.
	Err error
}

// noteAddress is what the ActivityPub ID of a note tells about it. Servers say
// it of notes of others, so it only says where to ask.
type noteAddress struct {
	origin string // in the form of netguard.Origin
	id     string // on that server
	// The author, by the name or the id. Misskey tells neither.
	username, userID string
}

// The forms are those of Misskey, and the two of Mastodon: the second is for
// accounts whose ActivityPub IDs have no name.
var noteAddressPattern = regexp.MustCompile(`^/(?:notes/([A-Za-z0-9]+)|users/([^/]+)/statuses/([0-9]+)|ap/users/([0-9]+)/statuses/([0-9]+))$`)

func (s *Service) parseNoteAddress(uri string) (noteAddress, bool) {
	u, err := url.Parse(uri)
	if err != nil || s.guard == nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return noteAddress{}, false
	}
	parts := noteAddressPattern.FindStringSubmatch(u.Path)
	if parts == nil {
		return noteAddress{}, false
	}
	origin, err := s.guard.Parse(u.Scheme + "://" + u.Host)
	if err != nil {
		return noteAddress{}, false
	}
	return noteAddress{origin: origin.String(), id: parts[1] + parts[3] + parts[5], username: parts[2], userID: parts[4]}, true
}

// addressOf returns where the original of a note is that the account reads.
func (a *activeAccount) addressOf(n misskey.Note) (noteAddress, bool) {
	address := noteAddress{origin: a.origin.String(), id: n.ID}
	if n.URI != "" {
		var ok bool
		if address, ok = a.service.parseNoteAddress(n.URI); !ok {
			return noteAddress{}, false
		}
	} else if n.User.Host != "" {
		return noteAddress{}, false
	}
	if address.username == "" && address.userID == "" {
		address.username = n.User.Username
	}
	return address, true
}

// FindOriginal returns a note that an account can read as the account has it
// that wrote it, which must belong to the same user: this one or another. The
// server of that account is asked, as another one could name any note.
//
// The error is ErrNotOwnNote if no account of the user has written it.
func (s *Service) FindOriginal(ctx context.Context, actor Actor, id uuid.UUID, noteID string) (NoteCopy, error) {
	if err := checkNoteID("note", noteID); err != nil {
		return NoteCopy{}, err
	}
	asked, err := s.crossConnections(ctx, actor, []uuid.UUID{id})
	if err != nil {
		return NoteCopy{}, err
	}
	var own *NoteCopy
	var address noteAddress
	err = s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) error {
		n, err := a.Note(ctx, noteID)
		if err != nil {
			return err
		}
		if a.isOwn(n) {
			own = a.copyOf(ctx, n)
			return nil
		}
		var known bool
		if address, known = a.addressOf(n); !known {
			return ErrNotOwnNote
		}
		return nil
	})
	if err != nil {
		return NoteCopy{}, err
	}
	if own != nil {
		return *own, nil
	}
	author, err := s.connectionAt(ctx, asked[0].OwnerID, address)
	if err != nil {
		return NoteCopy{}, err
	}
	return s.readOwn(ctx, actor, author, address.id)
}

// connectionAt returns the connection of a user whose account must have written
// a note, if the address of the note is true.
func (s *Service) connectionAt(ctx context.Context, owner uuid.UUID, address noteAddress) (uuid.UUID, error) {
	all, err := db.New(s.pool).ListConnectionsAt(ctx, db.ListConnectionsAtParams{OwnerID: owner, Origin: address.origin})
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("list the connections: %w", err)
	}
	for _, c := range all {
		if address.userID != "" && c.RemoteID == address.userID || address.userID == "" && strings.EqualFold(c.Username, address.username) {
			return c.ID, nil
		}
	}
	return uuid.UUID{}, ErrNotOwnNote
}

// readOwn reads a note that the account must have written.
func (s *Service) readOwn(ctx context.Context, actor Actor, id uuid.UUID, noteID string) (NoteCopy, error) {
	if err := checkNoteID("note", noteID); err != nil {
		return NoteCopy{}, err
	}
	var found NoteCopy
	err := s.useConnection(ctx, actor, id, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) error {
		n, err := a.Note(ctx, noteID)
		if err != nil {
			return err
		}
		if !a.isOwn(n) {
			return ErrNotOwnNote
		}
		found = *a.copyOf(ctx, n)
		return nil
	})
	return found, err
}

func (a *activeAccount) copyOf(ctx context.Context, n misskey.Note) *NoteCopy {
	return &NoteCopy{Connection: newConnection(a.connection, ""), ID: n.ID, Note: a.presentable(ctx, n)}
}

// crossPostID returns what the notes of a cross post have in common. It is made
// from the user too, so that nobody can name the posts of somebody else.
func crossPostID(owner uuid.UUID, draft string) uuid.UUID {
	if draft == "" {
		return uuid.NewV7()
	}
	hash := sha256.New()
	hash.Write(owner[:])
	hash.Write([]byte(draft))
	id := uuid.UUID(hash.Sum(nil)[:16])
	id[6], id[8] = id[6]&0x0f|0x80, id[8]&0x3f|0x80 // version 8, of one's own making
	return id
}

// recordCopy writes down that a note belongs to a cross post, if it was posted.
// If that fails, it can only be deleted alone, which is no reason to say that
// it was not posted.
func (s *Service) recordCopy(ctx context.Context, group uuid.UUID, r CrossResult) {
	if r.Outcome != CrossPosted || r.Posted.ID == "" {
		return
	}
	ctx, cancel := detached(ctx)
	defer cancel()
	_ = db.New(s.pool).RecordNoteCopy(ctx, db.RecordNoteCopyParams{ConnectionID: r.Connection.ID, NoteID: r.Posted.ID, CrosspostID: group})
}

// forgetCopy is for a note that is gone. A row that stays does no harm: the note
// is looked for before it is shown.
func (s *Service) forgetCopy(ctx context.Context, id uuid.UUID, noteID string) {
	ctx, cancel := detached(ctx)
	defer cancel()
	_ = db.New(s.pool).ForgetNoteCopy(ctx, db.ForgetNoteCopyParams{ConnectionID: id, NoteID: noteID})
}

// OtherCopies returns the notes of other accounts that were posted together with
// one that an account has written, as far as mikao knows. No server is asked, so
// Note is nil and they may be gone.
func (s *Service) OtherCopies(ctx context.Context, actor Actor, id uuid.UUID, noteID string) ([]NoteCopy, error) {
	asked, err := s.crossConnections(ctx, actor, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	rows, err := db.New(s.pool).ListOtherCopies(ctx, db.ListOtherCopiesParams{ConnectionID: id, NoteID: noteID, OwnerID: asked[0].OwnerID})
	if err != nil {
		return nil, fmt.Errorf("list the copies of a note: %w", err)
	}
	rows = rows[:min(len(rows), MaxTargets-1)] // More cannot be deleted at once.
	copies := make([]NoteCopy, len(rows))
	for i, row := range rows {
		copies[i] = NoteCopy{Connection: newConnection(row.Connection, ""), ID: row.NoteID}
	}
	return copies, nil
}

// FindCopies returns the original of a note, as FindOriginal does, and after it
// the notes of other accounts that were posted together with it. Those that are
// gone are left out. If one cannot be read, its Err says why, and it should
// not be deleted: nobody can see what that would be.
func (s *Service) FindCopies(ctx context.Context, actor Actor, id uuid.UUID, noteID string) ([]NoteCopy, error) {
	original, err := s.FindOriginal(ctx, actor, id, noteID)
	if err != nil {
		return nil, err
	}
	others, err := s.OtherCopies(ctx, actor, original.Connection.ID, original.ID)
	if err != nil {
		return nil, err
	}
	reading, cancel := context.WithTimeout(ctx, copiesWait)
	defer cancel()
	gone := make([]bool, len(others))
	each(len(others), func(i int) {
		found, err := s.readOwn(reading, actor, others[i].Connection.ID, others[i].ID)
		if err != nil {
			others[i].Err, gone[i] = err, errors.Is(err, misskey.ErrNotFound)
			return
		}
		others[i] = found
	})
	copies := []NoteCopy{original}
	for i, other := range others {
		if !gone[i] {
			copies = append(copies, other)
		}
	}
	return copies, nil
}

// OwnNote names a note of an account.
type OwnNote struct {
	ConnectionID uuid.UUID
	ID           string
}

// DeletionOutcome says what became of deleting a note.
type DeletionOutcome string

// The outcomes.
const (
	NoteDeleted DeletionOutcome = "deleted"
	// NoteGone means that it was not there any more.
	NoteGone DeletionOutcome = "gone"
	// NoteUnknown means that it may have been deleted or not. One can try
	// again without harm.
	NoteUnknown DeletionOutcome = "unknown"
	NoteStays   DeletionOutcome = "stays"
)

// Values returns the outcomes as text, for the TypeScript of the pages.
func (DeletionOutcome) Values() []string {
	return []string{string(NoteDeleted), string(NoteGone), string(NoteUnknown), string(NoteStays)}
}

// Deletion is what became of one note.
type Deletion struct {
	Connection Connection
	ID         string
	Outcome    DeletionOutcome
	Err        error // why, for the last two outcomes
}

// DeleteNotes deletes notes of several accounts of one user for good, each as
// DeleteNote does. All accounts must be the actor's own, or none is asked.
// What becomes of one note says nothing about the others.
//
// This goes on if the caller gives up.
func (s *Service) DeleteNotes(ctx context.Context, actor Actor, notes []OwnNote) ([]Deletion, error) {
	switch {
	case len(notes) == 0:
		return nil, &InputError{"notes", "are missing"}
	case len(notes) > MaxTargets:
		return nil, &InputError{"notes", fmt.Sprintf("are more than %d", MaxTargets)}
	}
	ids, seen := make([]uuid.UUID, len(notes)), map[OwnNote]bool{}
	for i, n := range notes {
		if err := checkNoteID("note", n.ID); err != nil {
			return nil, err
		}
		if seen[n] {
			return nil, &InputError{"notes", "have one of them twice"}
		}
		ids[i], seen[n] = n.ConnectionID, true
	}
	connections, err := s.crossConnections(ctx, actor, ids)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deletingLimit)
	defer cancel()
	results := make([]Deletion, len(notes))
	each(len(notes), func(i int) {
		r := Deletion{Connection: connections[i].present(), ID: notes[i].ID}
		err := s.DeleteNote(ctx, actor, notes[i].ConnectionID, notes[i].ID)
		switch {
		case err == nil:
			r.Outcome = NoteDeleted
		case errors.Is(err, misskey.ErrOutcomeUnknown):
			r.Outcome, r.Err = NoteUnknown, err
		case errors.Is(err, misskey.ErrNotFound):
			r.Outcome = NoteGone
			s.forgetCopy(ctx, notes[i].ConnectionID, notes[i].ID)
		default:
			r.Outcome, r.Err = NoteStays, err
		}
		results[i] = r
	})
	return results, nil
}
