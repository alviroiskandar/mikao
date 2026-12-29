package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
)

const (
	// MaxScheduled is how many scheduled posts a user may have that were
	// neither posted nor cancelled, over all accounts.
	MaxScheduled = 200
	// maxAhead is how far away their time may be.
	maxAhead = 366 * 24 * time.Hour
	// pastAllowed is for the current minute, which has begun already, for
	// whoever takes a while to send it, and for clocks that differ. It is
	// far below sentWithin, so such a post goes out at once.
	pastAllowed = 5 * time.Minute
	// maxScheduledContent is the size of one, as JSON.
	maxScheduledContent = 128 << 10
	// scheduledKept is how long one is remembered after it was posted or
	// cancelled, and maxPostedLately how many of them are listed.
	scheduledKept   = 7 * 24 * time.Hour
	maxPostedLately = 50
)

// ScheduledState says what became of a scheduled post.
type ScheduledState string

// The states. Only the scheduler makes one ScheduledSending, and only the
// owner takes one out of ScheduledFailed and ScheduledUnknown.
const (
	ScheduledPending ScheduledState = "pending"
	// ScheduledSending is written down before the server is asked.
	ScheduledSending ScheduledState = "sending"
	ScheduledPosted  ScheduledState = "posted"
	// ScheduledFailed means that it was not posted, and will not be.
	ScheduledFailed ScheduledState = "failed"
	// ScheduledUnknown means that it may have been posted or not. It is
	// never sent again unless the owner says so.
	ScheduledUnknown   ScheduledState = "unknown"
	ScheduledCancelled ScheduledState = "cancelled"
)

// Values returns the states as text, for the TypeScript of the pages.
func (ScheduledState) Values() []string {
	return []string{
		string(ScheduledPending), string(ScheduledSending), string(ScheduledPosted),
		string(ScheduledFailed), string(ScheduledUnknown), string(ScheduledCancelled),
	}
}

// ScheduledContent is what to post, with the names of what the post has
// only ids for. They are for whoever looks at it or changes it: mikao may
// not read the drive of an account.
type ScheduledContent struct {
	Post       Post                 `json:"post"`
	Files      []ScheduledFile      `json:"files"`
	Recipients []ScheduledRecipient `json:"recipients"`
	// OwnText means that others were scheduled with it that have another text.
	// It is left out if not, as the hash of a request covers this.
	OwnText bool `json:"ownText,omitempty"`
}

// ScheduledFile describes one of Post.FileIDs.
type ScheduledFile struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Sensitive   bool   `json:"sensitive"`
	// KeptUntil is as the server's answer to the upload had it. It is for
	// people; mikao goes by the id.
	KeptUntil *time.Time `json:"keptUntil,omitzero"`
}

// ScheduledRecipient describes one of Post.RecipientIDs.
type ScheduledRecipient struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Host     string `json:"host"` // empty for one of the account's server
}

// ScheduledPost is a post for later.
type ScheduledPost struct {
	ID           uuid.UUID
	ConnectionID uuid.UUID
	State        ScheduledState
	At           time.Time
	// Version changes with the content, the time and the outcome.
	Version int64
	// Content is nil once it was posted or cancelled.
	Content *ScheduledContent
	// Problem is why it failed or is unknown, why a pending one was not sent
	// yet, or ProblemOtherAudience for a posted one. It is empty if there is none.
	Problem       ScheduleProblem
	ProblemDetail string
	// NextTry is when a pending one is sent. It is later than At after a
	// problem.
	NextTry time.Time
	// NoteID is the note it became, or empty if that is not known.
	NoteID    string
	CreatedAt time.Time
	// ChangedAt is when a posted one was posted.
	ChangedAt time.Time
	// CrossPostID is shared by those that were scheduled together, or nil.
	CrossPostID *uuid.UUID
	// Together has these, itself included, if GetScheduled or ListScheduled
	// has returned it.
	Together []ScheduledTogether
}

func newScheduledPost(row db.ScheduledPost, abandoned bool) (ScheduledPost, error) {
	p := ScheduledPost{
		ID: row.ID, ConnectionID: row.ConnectionID, State: ScheduledState(row.State), At: row.DueAt, Version: row.Version,
		Problem: ScheduleProblem(row.Problem), ProblemDetail: row.ProblemDetail,
		NextTry: row.NextTryAt, NoteID: row.NoteID, CreatedAt: row.CreatedAt, ChangedAt: row.ChangedAt,
		CrossPostID: row.CrosspostID,
	}
	if abandoned {
		p.State, p.Problem, p.ProblemDetail = ScheduledUnknown, ProblemInterrupted, ""
	}
	if row.Content != nil {
		p.Content = &ScheduledContent{}
		if err := json.Unmarshal(row.Content, p.Content); err != nil {
			return ScheduledPost{}, fmt.Errorf("read the scheduled post %s: %w", row.ID, err)
		}
	}
	return p, nil
}

// check reports what is wrong with the content as far as one can tell
// without asking the server, and returns it as it is stored.
func (c ScheduledContent) check() ([]byte, error) {
	if err := c.Post.Check(); err != nil {
		return nil, err
	}
	fileIDs, recipientIDs := []string{}, []string{}
	for _, f := range c.Files {
		if len(f.Name) > 4*maxFileName {
			return nil, &InputError{"files", "have a name that is too long"}
		}
		fileIDs = append(fileIDs, f.ID)
	}
	for _, u := range c.Recipients {
		if _, err := ParseUserName(u.Username, ""); err != nil || len(u.Host) > 255 {
			return nil, &InputError{"recipients", "have a name that no user has"}
		}
		recipientIDs = append(recipientIDs, u.ID)
	}
	if !slices.Equal(fileIDs, c.Post.FileIDs) {
		return nil, &InputError{"files", "are not those of the post"}
	}
	if !slices.Equal(recipientIDs, c.Post.RecipientIDs) {
		return nil, &InputError{"recipients", "are not those of the post"}
	}
	encoded, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if len(encoded) > maxScheduledContent {
		return nil, &InputError{"text", "is too long to be stored"}
	}
	return encoded, nil
}

// CheckScheduleTime reports why nothing can be scheduled for a time, as an
// InputError.
func CheckScheduleTime(at time.Time) error {
	switch ahead := time.Until(at); {
	case ahead < -pastAllowed:
		return &InputError{"time", "is in the past"}
	case ahead > maxAhead:
		return &InputError{"time", "is more than a year ahead"}
	}
	return nil
}

// checkPost reports why a post would be refused now, so that its author
// need not find out at its time. If the server does not answer, that is no
// reason: it is asked again before the post is sent.
//
// It returns the content as it is to be stored: with the language that the
// account has set now, which its author can see, in place of the one that it
// will have then.
func (a *activeAccount) checkPost(ctx context.Context, at time.Time, c ScheduledContent, encoded []byte) ([]byte, error) {
	limits := Software(a.connection.Software).limits()
	for _, f := range c.Files {
		if err := limits.checkDescription(f.Description); err != nil {
			return nil, err
		}
	}
	if err := a.checkFileTimes(at, c.Post.FileIDs); err != nil {
		return nil, err
	}
	note, err := a.newNote(ctx, c.Post)
	if err != nil {
		if classify(explainRefusal(err)).retry {
			return encoded, nil
		}
		return nil, err
	}
	if note.Language == c.Post.Language {
		return encoded, nil
	}
	c.Post.Language = note.Language
	return json.Marshal(c)
}

// Schedule has a post sent at a time. key belongs to the draft, as for
// Post: whoever asks again with it gets the post that was scheduled the
// first time, and nothing is both posted and scheduled.
//
// The error is ErrAlreadyScheduled if the draft was scheduled in another
// version, and ErrStillSending or ErrKeyUsed if it was posted, or may have
// been.
func (s *Service) Schedule(ctx context.Context, actor Actor, id uuid.UUID, key string, at time.Time, content ScheduledContent) (ScheduledPost, error) {
	if err := checkSubmissionKey(key); err != nil {
		return ScheduledPost{}, err
	}
	encoded, err := content.check()
	if err != nil {
		return ScheduledPost{}, err
	}
	at = at.Truncate(time.Microsecond) // as PostgreSQL has it
	request := newScheduleRequest(id, key, at, encoded)

	var row db.ScheduledPost
	err = s.useConnection(ctx, actor, id, ActionConnectionSchedule, func(ctx context.Context, a *activeAccount) (err error) {
		// Before anything else can fail: an answer that got lost must not
		// look like a refusal later.
		var found bool
		row, found, err = request.earlier(ctx, db.New(s.pool))
		if found || err != nil {
			return err
		}
		if err := CheckScheduleTime(at); err != nil {
			return err
		}
		// The key goes with what was asked for, not with what is stored.
		stored, err := a.checkPost(ctx, at, content, encoded)
		if err != nil {
			return err
		}
		return s.change(ctx, actor, func(op *operation) (err error) {
			c, err := op.shareConnection(ctx, id)
			if err != nil {
				return err
			}
			if err := c.usable(); err != nil {
				return err
			}
			// Others that are made at the same time have to count.
			if err := op.LockNewScheduledPosts(ctx, c.OwnerID); err != nil {
				return fmt.Errorf("lock the user's new scheduled posts: %w", err)
			}
			row, found, err = request.earlier(ctx, op.Queries)
			if found || err != nil {
				return err
			}
			claimed, err := op.ClaimSubmission(ctx, db.ClaimSubmissionParams{
				ConnectionID: id, KeyHash: request.keyHash, ContentHash: request.contentHash,
			})
			if err != nil {
				return fmt.Errorf("remember the key of a scheduled post: %w", err)
			}
			if claimed == 0 { // Posted at this moment.
				return ErrStillSending
			}
			n, err := op.CountScheduledPostsOf(ctx, c.OwnerID)
			if err != nil {
				return fmt.Errorf("count the scheduled posts: %w", err)
			}
			if n >= MaxScheduled {
				return ErrTooManyScheduled
			}
			row, err = op.CreateScheduledPost(ctx, db.CreateScheduledPostParams{
				ID: uuid.NewV7(), ConnectionID: id, KeyHash: request.keyHash, Content: stored, DueAt: at,
			})
			if err != nil {
				return fmt.Errorf("write the scheduled post: %w", err)
			}
			return nil
		})
	})
	if err != nil {
		return ScheduledPost{}, explainRefusal(err)
	}
	return newScheduledPost(row, false)
}

type scheduleRequest struct {
	connectionID         uuid.UUID
	keyHash, contentHash []byte
}

func newScheduleRequest(connectionID uuid.UUID, key string, at time.Time, encoded []byte) scheduleRequest {
	// Not the hash that Post makes of the same content.
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = fmt.Fprintf(mac, "at %d ", at.UnixMicro())
	mac.Write(encoded)
	return scheduleRequest{connectionID, hashToken(config.NewSecret(key)), mac.Sum(nil)}
}

// earlier returns the post that the same request has scheduled before, or
// an error if the key was used for something else.
func (r scheduleRequest) earlier(ctx context.Context, q *db.Queries) (row db.ScheduledPost, found bool, err error) {
	params := db.GetSubmissionParams{ConnectionID: r.connectionID, KeyHash: r.keyHash, Sending: sendingKnown}
	submission, err := q.GetSubmission(ctx, params)
	known := !errors.Is(err, pgx.ErrNoRows)
	if known && err != nil {
		return row, false, fmt.Errorf("look for an earlier request: %w", err)
	}
	row, err = q.FindScheduledPostByKey(ctx, db.FindScheduledPostByKeyParams{ConnectionID: r.connectionID, KeyHash: r.keyHash})
	if err == nil && !known {
		// Both were written between the two questions, most likely by the same
		// request at the same time.
		if submission, err = q.GetSubmission(ctx, params); err != nil {
			return row, false, fmt.Errorf("look for an earlier request: %w", err)
		}
		known = true
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !known {
			return row, false, nil
		}
		if submission.NoteID == "" && !submission.Unknown {
			return row, false, ErrStillSending
		}
		return row, false, ErrKeyUsed
	case err != nil:
		return row, false, fmt.Errorf("look for an earlier request: %w", err)
	case known && bytes.Equal(submission.ContentHash, r.contentHash):
		return row, true, nil
	}
	return row, false, ErrAlreadyScheduled
}

// ScheduledPosts are those of an account.
type ScheduledPosts struct {
	// Waiting has those that were not posted yet, by their time. Some of
	// them failed or are unknown.
	Waiting []ScheduledPost
	// Posted has the latest ones, the last first, but before them those with
	// a problem.
	Posted []ScheduledPost
}

// ListScheduled returns the scheduled posts of an account. Like all that
// needs no server, it works while the connection is disabled or its key is
// invalid.
func (s *Service) ListScheduled(ctx context.Context, actor Actor, id uuid.UUID) (ScheduledPosts, error) {
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionReadScheduled, inAnyState); err != nil {
		return ScheduledPosts{}, err
	}
	queries := db.New(s.pool)
	waiting, err := queries.ListScheduledPosts(ctx, db.ListScheduledPostsParams{ConnectionID: id, Sending: sendingKnown})
	if err != nil {
		return ScheduledPosts{}, fmt.Errorf("list the scheduled posts: %w", err)
	}
	posted, err := queries.ListPostedLately(ctx, db.ListPostedLatelyParams{ConnectionID: id, MaxRows: maxPostedLately})
	if err != nil {
		return ScheduledPosts{}, fmt.Errorf("list the scheduled posts: %w", err)
	}
	list := ScheduledPosts{Waiting: make([]ScheduledPost, len(waiting)), Posted: make([]ScheduledPost, len(posted))}
	for i, row := range waiting {
		if list.Waiting[i], err = newScheduledPost(row.ScheduledPost, row.Abandoned); err != nil {
			return ScheduledPosts{}, err
		}
	}
	for i, row := range posted {
		if list.Posted[i], err = newScheduledPost(row, false); err != nil {
			return ScheduledPosts{}, err
		}
	}
	return list, s.addTogether(ctx, list.Waiting, list.Posted)
}

func inAnyState(ownedConnection) error { return nil }

// CountScheduledProblems returns how many scheduled posts of each of the
// actor's connections wait for a decision, by the connection's id.
func (s *Service) CountScheduledProblems(ctx context.Context, actor Actor) (map[uuid.UUID]int, error) {
	counts := map[uuid.UUID]int{}
	err := s.read(ctx, actor, func(op *operation) error {
		rows, err := op.CountScheduledProblems(ctx, db.CountScheduledProblemsParams{OwnerID: actor.userID, Sending: sendingKnown})
		if err != nil {
			return fmt.Errorf("count the scheduled posts: %w", err)
		}
		for _, row := range rows {
			counts[row.ConnectionID] = int(row.Problems)
		}
		return nil
	})
	return counts, err
}

// GetScheduled returns a scheduled post of an account.
func (s *Service) GetScheduled(ctx context.Context, actor Actor, id, postID uuid.UUID) (ScheduledPost, error) {
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionReadScheduled, inAnyState); err != nil {
		return ScheduledPost{}, err
	}
	found, err := s.getScheduled(ctx, id, postID)
	if err != nil {
		return ScheduledPost{}, err
	}
	one := []ScheduledPost{found}
	err = s.addTogether(ctx, one)
	return one[0], err
}

func (s *Service) getScheduled(ctx context.Context, id, postID uuid.UUID) (ScheduledPost, error) {
	row, err := db.New(s.pool).GetScheduledPost(ctx, db.GetScheduledPostParams{ID: postID, ConnectionID: id, Sending: sendingKnown})
	if err != nil {
		return ScheduledPost{}, scheduledReadError(err)
	}
	return newScheduledPost(row.ScheduledPost, row.Abandoned)
}

func scheduledReadError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("read the scheduled post: %w", err)
}

// EditScheduled changes a post that waits or has failed. A failed one waits
// for its new time then.
//
// The operations that change a scheduled post take the version that the
// actor has seen, or 0 if it does not matter. If it has another one now, or
// is in a state that does not allow this, the error says which: the
// scheduler may have been faster.
func (s *Service) EditScheduled(ctx context.Context, actor Actor, id, postID uuid.UUID, seen int64, at time.Time, content ScheduledContent) (ScheduledPost, error) {
	encoded, err := content.check()
	if err != nil {
		return ScheduledPost{}, err
	}
	at = at.Truncate(time.Microsecond)
	var edited ScheduledPost
	err = s.useConnection(ctx, actor, id, ActionConnectionEditScheduled, func(ctx context.Context, a *activeAccount) error {
		// First, so that nobody corrects what was posted already.
		now, err := s.getScheduled(ctx, id, postID)
		if err != nil {
			return err
		}
		if err := now.allows(seen, editable...); err != nil {
			return err
		}
		if !at.Equal(now.At) || now.State != ScheduledPending {
			if err := CheckScheduleTime(at); err != nil {
				return err
			}
		}
		if now.CrossPostID != nil {
			// Who changes the others later must not take this text for theirs.
			content.OwnText = now.Content.OwnText || content.Post.Text != now.Content.Post.Text
			if encoded, err = content.check(); err != nil {
				return err
			}
		}
		stored, err := a.checkPost(ctx, at, content, encoded)
		if err != nil {
			return err
		}
		edited, err = s.changeScheduled(ctx, actor, id, postID, func(_ ownedConnection, p ScheduledPost, row *db.ChangeScheduledPostParams) error {
			row.State, row.DueAt, row.Content = string(ScheduledPending), at, stored
			return p.allows(seen, editable...)
		})
		return err
	})
	if err != nil {
		return ScheduledPost{}, explainRefusal(err)
	}
	return edited, nil
}

// CancelScheduled deletes the text of a post that was not posted, or may
// not have been, and has it never sent.
func (s *Service) CancelScheduled(ctx context.Context, actor Actor, id, postID uuid.UUID, seen int64) (ScheduledPost, error) {
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionCancelScheduled, inAnyState); err != nil {
		return ScheduledPost{}, err
	}
	return s.changeScheduled(ctx, actor, id, postID, func(_ ownedConnection, p ScheduledPost, row *db.ChangeScheduledPostParams) error {
		row.State, row.Content = string(ScheduledCancelled), nil
		return p.allows(seen, ScheduledPending, ScheduledFailed, ScheduledUnknown)
	})
}

// RetryScheduled sends a post now that has failed.
func (s *Service) RetryScheduled(ctx context.Context, actor Actor, id, postID uuid.UUID, seen int64) (ScheduledPost, error) {
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionRetryScheduled, ownedConnection.usable); err != nil {
		return ScheduledPost{}, err
	}
	return s.changeScheduled(ctx, actor, id, postID, func(c ownedConnection, p ScheduledPost, row *db.ChangeScheduledPostParams) error {
		if err := p.allows(seen, ScheduledFailed); err != nil {
			return err
		}
		row.State, row.DueAt = string(ScheduledPending), time.Now()
		return c.usable()
	})
}

// ResolveScheduled takes the owner's word for whether an unknown post was
// posted. If it was not, it is sent at its time, or now if that is over. For
// one that was posted for others than its author chose, posted means that they
// know.
func (s *Service) ResolveScheduled(ctx context.Context, actor Actor, id, postID uuid.UUID, seen int64, posted bool) (ScheduledPost, error) {
	check := inAnyState
	if !posted {
		check = ownedConnection.usable
	}
	if _, err := s.beginUse(ctx, actor, id, ActionConnectionResolveScheduled, check); err != nil {
		return ScheduledPost{}, err
	}
	return s.changeScheduled(ctx, actor, id, postID, func(c ownedConnection, p ScheduledPost, row *db.ChangeScheduledPostParams) error {
		states := []ScheduledState{ScheduledUnknown}
		if posted && p.Problem == ProblemOtherAudience {
			states = append(states, ScheduledPosted)
		}
		if err := p.allows(seen, states...); err != nil {
			return err
		}
		if posted {
			row.State, row.Content = string(ScheduledPosted), nil
			return nil
		}
		row.State = string(ScheduledPending)
		if now := time.Now(); row.DueAt.Before(now) {
			row.DueAt = now
		}
		return check(c)
	})
}

// Editable reports whether EditScheduled allows its state.
func (p ScheduledPost) Editable() bool { return p.allows(0, editable...) == nil }

var editable = []ScheduledState{ScheduledPending, ScheduledFailed}

// allows returns nil if the post is in one of the states and still has the
// version that somebody has seen.
func (p ScheduledPost) allows(seen int64, states ...ScheduledState) error {
	if !slices.Contains(states, p.State) {
		return map[ScheduledState]error{
			ScheduledPending:   ErrScheduledPending,
			ScheduledSending:   ErrScheduledSending,
			ScheduledPosted:    ErrScheduledPosted,
			ScheduledFailed:    ErrScheduledFailed,
			ScheduledUnknown:   ErrScheduledUnknown,
			ScheduledCancelled: ErrScheduledCancelled,
		}[p.State]
	}
	if seen != 0 && seen != p.Version {
		return ErrScheduledChanged
	}
	return nil
}

// changeScheduled writes what change makes of a post, which stays as it is
// until then: the scheduler waits, or was faster. The actor must have been
// checked with beginUse.
func (s *Service) changeScheduled(
	ctx context.Context, actor Actor, id, postID uuid.UUID,
	change func(c ownedConnection, p ScheduledPost, row *db.ChangeScheduledPostParams) error,
) (ScheduledPost, error) {
	var changed ScheduledPost
	err := s.change(ctx, actor, func(op *operation) error {
		c, err := op.shareConnection(ctx, id)
		if err != nil {
			return err
		}
		changed, err = op.changeScheduled(ctx, c, postID, change)
		return err
	})
	return changed, err
}

func (op *operation) changeScheduled(
	ctx context.Context, c ownedConnection, postID uuid.UUID,
	change func(c ownedConnection, p ScheduledPost, row *db.ChangeScheduledPostParams) error,
) (ScheduledPost, error) {
	found, err := op.GetScheduledPostForUpdate(ctx, db.GetScheduledPostForUpdateParams{ID: postID, ConnectionID: c.ID, Sending: sendingKnown})
	if err != nil {
		return ScheduledPost{}, scheduledReadError(err)
	}
	before, err := newScheduledPost(found.ScheduledPost, found.Abandoned)
	if err != nil {
		return ScheduledPost{}, err
	}
	row := db.ChangeScheduledPostParams{
		ID: postID, State: found.ScheduledPost.State, Content: found.ScheduledPost.Content, DueAt: found.ScheduledPost.DueAt,
	}
	if err := change(c, before, &row); err != nil {
		return ScheduledPost{}, err
	}
	changed, err := op.ChangeScheduledPost(ctx, row)
	if err != nil {
		return ScheduledPost{}, fmt.Errorf("write the scheduled post: %w", err)
	}
	return newScheduledPost(changed, false)
}

// shareConnection returns a connection that the actor may use, whatever its
// state is. It stays as it is until the operation ends.
func (op *operation) shareConnection(ctx context.Context, id uuid.UUID) (ownedConnection, error) {
	c, err := op.readConnection(ctx, id, op.GetConnectionForShare, op.GetUserForShare)
	if err != nil {
		return ownedConnection{}, err
	}
	if !op.mayUse(c.OwnerID) {
		return ownedConnection{}, ErrNotFound
	}
	return c, nil
}

// ReadScheduledComposer returns a scheduled post with what is needed to
// change it, unless its state does not allow that. If what it replies to or quotes cannot be read any more, gone
// is true and the composer is one for a note of its own.
func (s *Service) ReadScheduledComposer(ctx context.Context, actor Actor, id, postID uuid.UUID) (p ScheduledPost, c Composer, gone bool, err error) {
	p, err = s.GetScheduled(ctx, actor, id, postID)
	if err != nil || !p.Editable() {
		return p, c, false, err
	}
	post := p.Content.Post
	c, err = s.ReadComposer(ctx, actor, id, post.ReplyID, post.QuoteID)
	if err == nil || post.ReplyID+post.QuoteID == "" {
		return p, c, false, err
	}
	if problem := classify(err); problem.retry || problem.unusable {
		return p, c, false, err
	}
	c, err = s.ReadComposer(ctx, actor, id, "", "")
	return p, c, true, err
}

// addScheduled tells the audit log how many scheduled posts go with a
// connection.
func (op *operation) addScheduled(ctx context.Context, id uuid.UUID, details Details) error {
	n, err := op.CountScheduledPostsFor(ctx, id)
	if err != nil {
		return fmt.Errorf("count the scheduled posts: %w", err)
	}
	if n > 0 {
		details["scheduled_posts"] = strconv.FormatInt(n, 10)
	}
	return nil
}

// ScheduledFileOf describes a file that was uploaded.
func ScheduledFileOf(f misskey.DriveFile) ScheduledFile {
	return ScheduledFile{ID: f.ID, Name: f.Name, Description: f.Comment, Sensitive: f.Sensitive, KeptUntil: f.KeptUntil}
}
