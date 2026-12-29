package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/db"
	"mikao/internal/misskey"
)

// The scheduler sends the posts of scheduled.go. Several may run at the same
// time, in one process or in many, and any of them can end at any moment.
//
// A post is first reserved, which changes nothing for its owner. Whoever has
// reserved it reads what it takes to send it. Only then, right before the
// server is asked to post it, does one transaction look whether it is still
// wanted and allowed, and write down that it is being sent. Until that is
// committed, the owner can change or cancel the post, and nothing was sent.
// Afterwards nobody sends it again, whatever happens to this process.

const (
	// sentWithin is how late a post is still sent. Later it fails, and its
	// owner decides: hours later it may not make sense any more, and many
	// of them must not go out at once.
	sentWithin = time.Hour

	// prepareLimit is how long preparing a post may take. It must be
	// shorter than reservedFor, after which another scheduler takes it.
	prepareLimit = 45 * time.Second
	reservedFor  = 2 * time.Minute
	// sendLimit is how long sending it may take, which is more than one
	// call can. It must be shorter than sendingKnown, after which the
	// post counts as unknown.
	sendLimit = 45 * time.Second
	// pauseLimit is how long it may take from the transaction to sending.
	// It takes no time, unless the whole computer was asleep.
	pauseLimit = 15 * time.Second

	// How many posts one process sends at once: in all, of one user, and
	// to one server. Of an account, it is one after the other, so that
	// they appear in order.
	sentAtOnce          = 32
	sentAtOncePerUser   = 4
	sentAtOncePerServer = 4

	// The pause after a failure doubles each time, up to the longest.
	firstRetry   = 30 * time.Second
	longestRetry = 10 * time.Minute
)

var (
	errWithdrawn = errors.New("the post was changed, cancelled or taken over")
	errPaused    = errors.New("mikao was paused before it sent the post")
)

// reservedPost is a post that this scheduler prepares or sends.
type reservedPost struct {
	db.ScheduledPost
	claim  uuid.UUID
	owner  uuid.UUID
	server string
	words  Words
}

// RunScheduler sends scheduled posts until ctx ends, and then only finishes
// what it has begun to send. That can take as long as a call to a server.
// It looks for posts that are due this often.
func (s *Service) RunScheduler(ctx context.Context, every time.Duration, log *slog.Logger) {
	finishing := context.WithoutCancel(ctx)
	running := map[uuid.UUID]reservedPost{}
	done := make(chan uuid.UUID)
	tick := time.NewTicker(every)
	defer tick.Stop()

	s.settleScheduled(ctx, log)
	for ctx.Err() == nil {
		for len(running) < sentAtOnce {
			p, err := s.reserve(ctx, running)
			if err != nil {
				if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
					log.Error("scheduler: cannot look for posts", "error", err)
				}
				break
			}
			running[p.claim] = p
			go func() {
				s.sendScheduled(ctx, finishing, p, log)
				done <- p.claim
			}()
		}
		select {
		case <-tick.C:
			s.settleScheduled(ctx, log)
		case claim := <-done:
			delete(running, claim)
		case <-ctx.Done():
		}
	}
	// Each has a limit of its own.
	for range running {
		<-done
	}
}

// settleScheduled writes down what became of posts for which it is too late:
// those that a scheduler was sending when it ended, and those that were not
// sent in time.
func (s *Service) settleScheduled(ctx context.Context, log *slog.Logger) {
	queries := db.New(s.pool)
	abandoned, err := queries.GiveUpAbandonedScheduledPosts(ctx, sendingKnown)
	var missed int64
	if err == nil {
		missed, err = queries.FailMissedScheduledPosts(ctx, db.FailMissedScheduledPostsParams{SentWithin: sentWithin, Reserved: reservedFor})
	}
	if err != nil && ctx.Err() == nil {
		log.Error("scheduler: cannot settle posts", "error", err)
	}
	if abandoned+missed > 0 {
		log.Warn("scheduler: posts were not sent as planned", "unknown", abandoned, "too_late", missed)
	}
}

// reserve finds a post that is due, of nobody who has too many running. The
// error is pgx.ErrNoRows if there is none.
func (s *Service) reserve(ctx context.Context, running map[uuid.UUID]reservedPost) (reservedPost, error) {
	// Not nil: that would be NULL, which nothing differs from.
	params := db.ReserveScheduledPostParams{
		SentWithin: sentWithin, Reserved: reservedFor,
		BusyConnections: []uuid.UUID{}, BusyOwners: []uuid.UUID{}, BusyServers: []string{},
	}
	owners, servers := map[uuid.UUID]int{}, map[string]int{}
	for _, p := range running {
		params.BusyConnections = append(params.BusyConnections, p.ConnectionID)
		if owners[p.owner]++; owners[p.owner] == sentAtOncePerUser {
			params.BusyOwners = append(params.BusyOwners, p.owner)
		}
		if servers[p.server]++; servers[p.server] == sentAtOncePerServer {
			params.BusyServers = append(params.BusyServers, p.server)
		}
	}
	p := reservedPost{claim: uuid.New()}
	params.Claim = &p.claim
	err := s.transaction(ctx, pgx.ReadWrite, func(q *db.Queries) (err error) {
		p.ScheduledPost, err = q.ReserveScheduledPost(ctx, params)
		if err != nil {
			return err
		}
		c, err := q.GetConnection(ctx, p.ConnectionID)
		p.owner, p.server, p.words = c.OwnerID, c.Origin, Software(c.Software).abilities().Words
		return err
	})
	return p, err
}

// sendScheduled sends a post that was reserved, and writes down what became
// of it. stopping ends when the process should; then nothing more is sent.
// finishing lets go on what has begun.
func (s *Service) sendScheduled(stopping, finishing context.Context, p reservedPost, log *slog.Logger) {
	log = log.With("post", p.ID, "connection", p.ConnectionID)
	var posted Posted
	var content ScheduledContent
	err := json.Unmarshal(p.Content, &content)
	if err == nil {
		// Always through here: it finds out whether the owner may still use
		// the connection.
		err = s.useConnection(stopping, AsUser(p.owner), p.ConnectionID, ActionConnectionPost, func(ctx context.Context, a *activeAccount) error {
			posted, err = a.postScheduled(ctx, finishing, p, content.Post)
			return err
		})
		err = explainRefusal(err)
	}
	if errors.Is(err, errWithdrawn) {
		return
	}

	// It must be written down even if the database is away for a moment.
	// If that fails, the post becomes unknown.
	ctx, cancel := detached(finishing)
	defer cancel()
	for {
		state, writeErr := s.writeOutcome(ctx, p, posted, err, stopping.Err() != nil)
		if writeErr == nil {
			log.Info("scheduler: post", "state", state, "error", err)
			return
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			log.Error("scheduler: the outcome of a post could not be written down", "outcome", err, "error", writeErr)
			return
		}
	}
}

// postScheduled posts a note once, or returns an error that says whether
// this can have happened.
func (a *activeAccount) postScheduled(ctx, finishing context.Context, p reservedPost, post Post) (Posted, error) {
	preparing, cancel := context.WithTimeout(ctx, prepareLimit)
	defer cancel()
	note, err := a.newNote(preparing, post)
	if err != nil {
		return Posted{}, err
	}
	began := time.Now()
	if err := a.beginSending(preparing, p); err != nil {
		return Posted{}, err
	}
	sending, cancel := context.WithTimeout(finishing, sendLimit)
	defer cancel()
	// Without the monotonic clock, which stands still while a computer is
	// asleep. The post may have been given up since.
	if time.Now().Round(0).Sub(began.Round(0)) > pauseLimit {
		return Posted{}, errPaused
	}
	// The same for the same content, also if its owner has said meanwhile that
	// it was not posted.
	key := sha256.Sum256(append(p.ID[:], p.Content...))
	note.Key = hex.EncodeToString(key[:])
	made, err := a.CreateNote(sending, note)
	if err == nil || errors.Is(err, misskey.ErrOutcomeUnknown) {
		after, cancel := detached(finishing)
		defer cancel()
		a.changed(after)
	}
	return Posted{ID: made.ID, Warning: otherAudience(a.can().Words, note, made)}, err
}

// beginSending writes down that a post is being sent, if it is still wanted
// and the account may still be used. Whatever could forbid it waits until
// this is committed, or was committed before and is seen here.
func (a *activeAccount) beginSending(ctx context.Context, p reservedPost) error {
	return a.service.change(ctx, AsUser(p.owner), func(op *operation) error {
		c, err := op.shareConnection(ctx, p.ConnectionID)
		if err != nil {
			return err
		}
		if err := c.usable(); err != nil {
			return err
		}
		if c.KeyGeneration != a.connection.KeyGeneration {
			return errWithNewKey
		}
		n, err := op.BeginSendingScheduledPost(ctx, db.BeginSendingScheduledPostParams{ID: p.ID, Claim: &p.claim, SentWithin: sentWithin})
		if err != nil {
			return fmt.Errorf("write down that a post is sent: %w", err)
		}
		if n == 0 {
			return errWithdrawn
		}
		return nil
	})
}

// errWithNewKey leads to another try, which uses the new key.
var errWithNewKey = errors.New("the connection has got another key")

// writeOutcome writes down what became of a post, unless the claim is lost:
// then its owner or another scheduler has decided something else.
func (s *Service) writeOutcome(ctx context.Context, p reservedPost, posted Posted, err error, stopping bool) (ScheduledState, error) {
	queries := db.New(s.pool)
	finish := func(to ScheduledState, about ScheduleProblem, detail string, from ...string) (ScheduledState, error) {
		n, err := queries.FinishScheduledPost(ctx, db.FinishScheduledPostParams{
			ID: p.ID, Claim: &p.claim, State: string(to), NoteID: posted.ID,
			Problem: string(about), ProblemDetail: detail, FromStates: from,
		})
		if err == nil && n == 0 {
			return "taken over", nil
		}
		return to, err
	}
	const pending, sending, unknown = string(ScheduledPending), string(ScheduledSending), string(ScheduledUnknown)
	if err == nil {
		if posted.Warning != "" {
			return finish(ScheduledPosted, ProblemOtherAudience, posted.Warning, sending, unknown)
		}
		// Also if somebody has given it up because this was too slow.
		return finish(ScheduledPosted, "", "", sending, unknown)
	}
	found := classify(err)
	if found.unknown {
		return finish(ScheduledUnknown, found.name, "", sending)
	}
	if found.retry || found.unusable {
		wait := min(firstRetry<<min(max(p.Attempts-1, 0), 10), longestRetry)
		switch after := retryAfterOf(err); {
		case after > 0:
			wait = after
		case stopping:
			wait, found.name = 0, ""
		case errors.Is(err, errWithNewKey):
			wait = 0
		case found.unusable:
			// It is not looked at before the connection can be used.
			wait = firstRetry
		}
		if time.Until(p.DueAt.Add(sentWithin)) > wait {
			if found.name == problemRateLimited {
				if err := queries.HoldScheduledPosts(ctx, db.HoldScheduledPostsParams{ConnectionID: p.ConnectionID, Wait: wait}); err != nil {
					return "", err
				}
			}
			n, err := queries.PostponeScheduledPost(ctx, db.PostponeScheduledPostParams{
				ID: p.ID, Claim: &p.claim, Wait: wait, Problem: string(found.name),
			})
			if err != nil || n > 0 {
				return ScheduledPending, err
			}
			// Whoever has seen that it is unknown must not find it sent
			// again by itself.
		}
	}
	return finish(ScheduledFailed, found.name, detailOf(p.words, err), pending, sending, unknown)
}

// detailOf returns more about an error than its problem tells, in words
// that are safe to show.
func detailOf(words Words, err error) string {
	var input *InputError
	var remote *misskey.Error
	switch {
	case errors.As(err, &input):
		return "The " + words.SayInput(input) + "."
	case errors.As(err, &remote) && errors.Is(remote.Kind, misskey.ErrRefused):
		return remote.Code
	}
	return ""
}

func retryAfterOf(err error) time.Duration {
	var remote *misskey.Error
	if errors.As(err, &remote) {
		return remote.RetryAfter
	}
	return 0
}
