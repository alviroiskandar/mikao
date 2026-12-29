package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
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

// submissionHashes returns what the database remembers of a key and of what is
// posted with it.
func submissionHashes(key string, content any) (keyHash, contentHash []byte, err error) {
	encoded, err := json.Marshal(content)
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(encoded)
	return hashToken(config.NewSecret(key)), mac.Sum(nil), nil
}

// Posted is a note that was posted.
type Posted struct {
	ID string
	// Note is nil if the server did not describe the note in a way that
	// can be shown. It was posted all the same.
	Note *misskey.Note
	// Warning says in sentences what the server has made otherwise than
	// asked for, so that others see the note than its author wants. It is
	// empty if there is nothing to say.
	Warning string
}

// submit posts a note, unless one was posted with the same key: then it
// returns that one. content is what makes the note another one, and wish has
// the audience that its author asks for, as far as they do. prepare checks it and says what to send; as long as it fails, nothing is sent.
//
// The error is ErrStillSending, ErrKeyUsed or ErrAlreadyScheduled if the key
// is taken, or
// misskey.ErrOutcomeUnknown if nobody knows whether the note was posted.
// After any other error it was not, and the key can be used again.
//
// This goes on if the caller gives up, so that the outcome is known.
func (a *activeAccount) submit(ctx context.Context, key string, content any, wish misskey.NewNote, prepare func(context.Context) (misskey.NewNote, error)) (Posted, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendingLimit)
	defer cancel()
	keyHash, contentHash, err := submissionHashes(key, content)
	if err != nil {
		return Posted{}, err
	}
	queries, id := db.New(a.service.pool), a.connection.ID

	claimed, err := queries.ClaimSubmission(ctx, db.ClaimSubmissionParams{ConnectionID: id, KeyHash: keyHash, ContentHash: contentHash})
	if err != nil {
		return Posted{}, fmt.Errorf("remember a note before it is posted: %w", err)
	}
	if claimed == 0 {
		return a.submitted(ctx, keyHash, contentHash, wish)
	}

	posted, err := a.post(ctx, hex.EncodeToString(contentHash), prepare)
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

// post posts a note. key tells the server that it is the same note, if a
// request arrives there twice. That is not what keeps mikao from posting twice.
func (a *activeAccount) post(ctx context.Context, key string, prepare func(context.Context) (misskey.NewNote, error)) (Posted, error) {
	note, err := prepare(ctx)
	if err != nil {
		return Posted{}, err
	}
	note.Key = key
	made, err := a.CreateNote(ctx, note)
	if err != nil {
		return Posted{}, err
	}
	return a.posted(ctx, note, made), nil
}

// posted presents a note that exists. Nothing about it is an error: that
// would look as if it had not been posted.
func (a *activeAccount) posted(ctx context.Context, asked misskey.NewNote, n misskey.Note) Posted {
	return Posted{ID: n.ID, Note: a.presentable(ctx, n), Warning: otherAudience(a.can().Words, asked, n)}
}

// presentable completes a note, or returns nil if it cannot be shown.
func (a *activeAccount) presentable(ctx context.Context, n misskey.Note) *misskey.Note {
	notes := []misskey.Note{n}
	if n.User.ID == "" || n.User.Username == "" || a.complete(ctx, notes) != nil {
		return nil
	}
	return &notes[0]
}

// otherAudience says how the audience of a note that was made differs from
// what was asked for, or returns nothing. mikao asks for nothing that it knows
// a server to change, but servers have rules of their own, and new ones.
func otherAudience(words Words, asked misskey.NewNote, made misskey.Note) string {
	if made.Visibility == "" {
		return "" // The server did not describe the note.
	}
	var said []string
	if asked.Visibility != "" && made.Visibility != asked.Visibility {
		now := "something that mikao does not know"
		if slices.Contains(fromWidest, made.Visibility) {
			now = `"` + words.Visibility(made.Visibility) + `"`
		}
		said = append(said, words.Say("The server has changed who can see the note: that is ")+now+" now, and not "+strconv.Quote(words.Visibility(asked.Visibility))+".")
	}
	switch {
	case asked.LocalOnly && !made.LocalOnly:
		said = append(said, "The note does not stay on its server: the server sends it to others too.")
	case made.LocalOnly && !asked.LocalOnly:
		said = append(said, "The server keeps the note to itself: nobody on other servers gets it.")
	}
	said = append(said, otherNames(asked, made)...)
	if len(said) == 0 {
		return ""
	}
	return strings.Join(append(said, words.Say("If you do not want that, delete the note.")), " ")
}

// otherNames compares whom a note names with whom it should, where that decides
// who gets it.
func otherNames(asked misskey.NewNote, made misskey.Note) (said []string) {
	if made.Extra == nil || made.IsPureRenote() {
		return nil
	}
	missing := len(asked.VisibleUserIDs)
	var others []string
	for _, user := range made.Extra.Mentions {
		if slices.Contains(asked.VisibleUserIDs, user.ID) {
			missing--
		} else if user.ID != made.User.ID {
			others = append(others, "@"+acct(user))
		}
	}
	if asked.Visibility == misskey.VisibilitySpecified && len(others) > 0 {
		said = append(said, "The server has sent it to users whom you did not choose: "+strings.Join(others, ", ")+".")
	}
	if missing > 0 {
		said = append(said, fmt.Sprintf("The server has not told all whom you chose: %d of %d do not get it, perhaps because the account blocks them.", missing, len(asked.VisibleUserIDs)))
	}
	return said
}

// submitted returns what became of an earlier request with the same key.
func (a *activeAccount) submitted(ctx context.Context, keyHash, contentHash []byte, wish misskey.NewNote) (Posted, error) {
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
		// It may have had to stay on the server because of another note, which
		// is not read again.
		wish.LocalOnly = wish.LocalOnly || n.LocalOnly
		return a.posted(ctx, wish, n), nil
	case earlier.Unknown:
		return Posted{}, fmt.Errorf("an earlier request: %w", misskey.ErrOutcomeUnknown)
	}
	return Posted{}, ErrStillSending
}
