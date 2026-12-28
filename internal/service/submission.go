package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
)

// Misskey posts a note as often as it is asked to. So whoever asks mikao
// makes up a key for each note, and asks with the same one again if no
// answer came. The database remembers the keys, since a restart is just
// when somebody asks again.

const (
	// sendingLimit is how long posting a note may take, and sendingKnown
	// how long somebody else waits for its outcome before it counts as
	// unknown. The first must be shorter.
	sendingLimit = time.Minute
	sendingKnown = 2 * time.Minute
	// submissionsKept is how long a key is remembered.
	submissionsKept = 7 * 24 * time.Hour
)

var submissionKeyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{20,64}$`)

// NewSubmissionKey returns a key for one note, for Post and Renote.
func NewSubmissionKey() string { return newToken().Reveal() }

func checkSubmissionKey(key string) error {
	if !submissionKeyPattern.MatchString(key) {
		return &InputError{"key", "must have 20 to 64 letters, digits or hyphens"}
	}
	return nil
}

// Posted is a note that was posted.
type Posted struct {
	ID string
	// Note is nil if the server did not describe the note in a way that
	// can be shown. It was posted all the same.
	Note *misskey.Note
}

// submit posts a note, unless one was posted with the same key: then it
// returns that one. content is what makes the note another one. prepare
// checks it and says what to send; as long as it fails, nothing is sent.
//
// The error is ErrStillSending, ErrKeyUsed or ErrAlreadyScheduled if the key
// is taken, or
// misskey.ErrOutcomeUnknown if nobody knows whether the note was posted.
// After any other error it was not, and the key can be used again.
//
// This goes on if the caller gives up, so that the outcome is known.
func (a *activeAccount) submit(ctx context.Context, key string, content any, prepare func(context.Context) (misskey.NewNote, error)) (Posted, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendingLimit)
	defer cancel()
	encoded, err := json.Marshal(content)
	if err != nil {
		return Posted{}, err
	}
	queries := db.New(a.service.pool)
	id, keyHash := a.connection.ID, hashToken(config.NewSecret(key))
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(encoded)
	contentHash := mac.Sum(nil)

	claimed, err := queries.ClaimSubmission(ctx, db.ClaimSubmissionParams{ConnectionID: id, KeyHash: keyHash, ContentHash: contentHash})
	if err != nil {
		return Posted{}, fmt.Errorf("remember a note before it is posted: %w", err)
	}
	if claimed == 0 {
		return a.submitted(ctx, keyHash, contentHash)
	}

	posted, err := a.post(ctx, prepare)
	// What the account can do is over; writing it down must not fail for
	// lack of time.
	ctx, cancel = detached(ctx)
	defer cancel()
	var writeErr error
	if unknown := errors.Is(err, misskey.ErrOutcomeUnknown); err == nil || unknown {
		a.changed(ctx)
		writeErr = queries.FinishSubmission(ctx, db.FinishSubmissionParams{
			ConnectionID: id, KeyHash: keyHash, NoteID: posted.ID, OutcomeUnknown: unknown,
		})
	} else {
		writeErr = queries.ReleaseSubmission(ctx, db.ReleaseSubmissionParams{ConnectionID: id, KeyHash: keyHash})
	}
	if err != nil && writeErr != nil {
		return Posted{}, fmt.Errorf("%w; and its outcome could not be written down: %s", err, writeErr.Error())
	}
	// If the note was posted, that is what counts. Without the record the
	// key leads to an unknown outcome and never to a second note.
	return posted, err
}

func (a *activeAccount) post(ctx context.Context, prepare func(context.Context) (misskey.NewNote, error)) (Posted, error) {
	note, err := prepare(ctx)
	if err != nil {
		return Posted{}, err
	}
	made, err := a.CreateNote(ctx, note)
	if err != nil {
		return Posted{}, err
	}
	return a.posted(ctx, made), nil
}

// posted presents a note that exists. Nothing about it is an error: that
// would look as if it had not been posted.
func (a *activeAccount) posted(ctx context.Context, n misskey.Note) Posted {
	result := Posted{ID: n.ID}
	if n.User.ID == "" || n.User.Username == "" {
		return result
	}
	notes := []misskey.Note{n}
	if a.complete(ctx, notes) == nil {
		result.Note = &notes[0]
	}
	return result
}

// submitted returns what became of an earlier request with the same key.
func (a *activeAccount) submitted(ctx context.Context, keyHash, contentHash []byte) (Posted, error) {
	earlier, err := db.New(a.service.pool).GetSubmission(ctx, db.GetSubmissionParams{
		ConnectionID: a.connection.ID, KeyHash: keyHash, Sending: sendingKnown,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows): // The server has refused it just now.
		return Posted{}, ErrStillSending
	case err != nil:
		return Posted{}, fmt.Errorf("look for an earlier request: %w", err)
	case !bytes.Equal(earlier.ContentHash, contentHash):
		_, err := db.New(a.service.pool).FindScheduledPostByKey(ctx, db.FindScheduledPostByKeyParams{ConnectionID: a.connection.ID, KeyHash: keyHash})
		if err == nil {
			return Posted{}, ErrAlreadyScheduled
		}
		return Posted{}, ErrKeyUsed
	case earlier.NoteID != "":
		n, err := a.Note(ctx, earlier.NoteID)
		if err != nil {
			return Posted{ID: earlier.NoteID}, nil
		}
		return a.posted(ctx, n), nil
	case earlier.Unknown:
		return Posted{}, fmt.Errorf("an earlier request: %w", misskey.ErrOutcomeUnknown)
	}
	return Posted{}, ErrStillSending
}
