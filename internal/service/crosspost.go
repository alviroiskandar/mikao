package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
)

// A cross post is a new note that several accounts of one user post. Each
// posts one of its own, with a key of its own in submissions, so that asking
// again posts nothing twice. Nothing is sent before every account has been
// checked. After that, one server can still refuse what others have posted
// already: there is an outcome for each account.

const (
	// MaxTargets is how many accounts can post something together.
	MaxTargets = 10
	// crossPostBegins is for how long posts to one server are begun, one after
	// the other. Later ones are not sent, and their author can try again.
	crossPostBegins = 2 * time.Minute
)

// CrossPost is what several accounts are to post.
type CrossPost struct {
	// Post is what they have in common. It has no files, as those belong to
	// the drive of one account.
	Post    Post
	Targets []CrossTarget
}

// CrossTarget is one of the accounts.
type CrossTarget struct {
	ConnectionID uuid.UUID
	// Key is that of Post and Schedule, made up for this account.
	Key string
	// Text is a text for this account alone, or nil for the common one.
	Text *string
	// Files are in the drive of the account.
	Files []ScheduledFile
}

// CrossOutcome says what became of a cross post on one account.
type CrossOutcome string

// The outcomes.
const (
	CrossPosted    CrossOutcome = "posted"
	CrossScheduled CrossOutcome = "scheduled"
	// CrossSending means that it may be posted at this moment.
	CrossSending CrossOutcome = "sending"
	// CrossUnknown means that it may have been posted or not. It is never
	// sent again unless the author says so, with a new key.
	CrossUnknown CrossOutcome = "unknown"
	// CrossRefused means that it was not posted, because of this account.
	CrossRefused CrossOutcome = "refused"
	// CrossNotSent means that it was not posted, but nothing is known to be
	// wrong with this account.
	CrossNotSent CrossOutcome = "not_sent"
)

// Values returns the outcomes as text, for the TypeScript of the pages.
func (CrossOutcome) Values() []string {
	return []string{
		string(CrossPosted), string(CrossScheduled), string(CrossSending),
		string(CrossUnknown), string(CrossRefused), string(CrossNotSent),
	}
}

// CrossResult is what became of a cross post on one account.
type CrossResult struct {
	Connection Connection
	Outcome    CrossOutcome
	Posted     Posted         // for CrossPosted
	Scheduled  *ScheduledPost // for CrossScheduled, or one that could not be changed
	Err        error          // why, for the last four outcomes; it may be nil
	// Warnings say in sentences what the account's server will show in
	// another way than the author may think.
	Warnings []string
}

func (r *CrossResult) fails(err error) { r.Outcome, r.Err = CrossRefused, err }

// submitted sets what became of asking an account to post.
func (r *CrossResult) submitted(posted Posted, err error) {
	r.Posted, r.Err = posted, err
	switch {
	case err == nil:
		r.Outcome = CrossPosted
	case errors.Is(err, ErrStillSending):
		r.Outcome = CrossSending
	case errors.Is(err, misskey.ErrOutcomeUnknown), errors.Is(err, ErrKeyUsed), errors.Is(err, ErrAlreadyScheduled):
		r.Outcome = CrossUnknown
	default:
		r.Outcome = CrossRefused
	}
}

// AllCross reports whether all results have an outcome.
func AllCross(results []CrossResult, outcome CrossOutcome) bool {
	for _, r := range results {
		if r.Outcome != outcome {
			return false
		}
	}
	return true
}

// contentFor returns what one account posts. The lists are never nil: a draft
// that one account was asked to post alone must be the same content here.
func (p CrossPost) contentFor(t CrossTarget) ScheduledContent {
	post := p.Post
	if t.Text != nil {
		post.Text = *t.Text
	}
	post.RecipientIDs, post.FileIDs = []string{}, []string{}
	for _, f := range t.Files {
		post.FileIDs = append(post.FileIDs, f.ID)
	}
	return ScheduledContent{Post: post, Files: t.Files, OwnText: t.Text != nil}
}

// check reports what is wrong with a cross post as a whole.
func (p CrossPost) check() error {
	switch {
	case len(p.Targets) == 0:
		return &InputError{"accounts", "are missing"}
	case len(p.Targets) > MaxTargets:
		return &InputError{"accounts", fmt.Sprintf("are more than %d", MaxTargets)}
	case p.Post.ReplyID != "" || p.Post.QuoteID != "":
		return &InputError{"note", "cannot be a reply or a quote if several accounts post it: the other note is on one server"}
	case p.Post.Visibility == misskey.VisibilitySpecified || len(p.Post.RecipientIDs) > 0:
		return &InputError{"visibility", "cannot be direct if several accounts post the note"}
	case p.Post.LocalOnly:
		return &InputError{"note", "cannot stay on its server if several accounts post it"}
	case len(p.Post.FileIDs) > 0:
		return &InputError{"files", "must be given for each account"}
	}
	seen := map[uuid.UUID]bool{}
	for _, t := range p.Targets {
		if seen[t.ConnectionID] {
			return &InputError{"accounts", "have one of them twice"}
		}
		seen[t.ConnectionID] = true
	}
	return nil
}

func (p CrossPost) checkKeys() error {
	for _, t := range p.Targets {
		if err := checkSubmissionKey(t.Key); err != nil {
			return err
		}
	}
	return nil
}

// crossConnections returns the connections with some ids. They must all belong to
// one owner, for whom the actor may use them, or none is returned.
func (s *Service) crossConnections(ctx context.Context, actor Actor, ids []uuid.UUID) ([]ownedConnection, error) {
	found := make([]ownedConnection, len(ids))
	err := s.read(ctx, actor, func(op *operation) error {
		for i, id := range ids {
			c, err := op.connection(ctx, id)
			if errors.Is(err, ErrNotFound) || err == nil && !op.mayUse(c.OwnerID) {
				return ErrAccountNotFound
			}
			if err != nil {
				return err
			}
			if c.OwnerID != found[0].OwnerID && i > 0 {
				return &InputError{"accounts", "belong to several users"}
			}
			found[i] = c
		}
		return nil
	})
	return found, err
}

// beginCross reads the connections of a cross post, and returns a result for each.
func (s *Service) beginCross(ctx context.Context, actor Actor, targets []CrossTarget) ([]ownedConnection, []CrossResult, error) {
	ids := make([]uuid.UUID, len(targets))
	for i, t := range targets {
		ids[i] = t.ConnectionID
	}
	connections, err := s.crossConnections(ctx, actor, ids)
	if err != nil {
		return nil, nil, err
	}
	results := make([]CrossResult, len(targets))
	for i, c := range connections {
		results[i] = CrossResult{Connection: c.present(), Outcome: CrossNotSent}
	}
	return connections, results, nil
}

// each calls do for all accounts of a cross post at once.
func each(n int, do func(i int)) {
	var doing sync.WaitGroup
	for i := range n {
		doing.Go(func() { do(i) })
	}
	doing.Wait()
}

// checkCross finds out whether the accounts could post this now, but for those that
// skip names. It asks no server to do anything.
func (s *Service) checkCross(ctx context.Context, action Action, p CrossPost, connections []ownedConnection, results []CrossResult, skip func(i int) bool) error {
	bare := bareNames(connections, p)
	each(len(results), func(i int) {
		if skip != nil && skip(i) {
			return
		}
		err := s.fits(ctx, action, p.contentFor(p.Targets[i]), connections[i], bare[i], &results[i])
		if err != nil {
			results[i].fails(explainRefusal(err))
		}
	})
	return ctx.Err()
}

func (s *Service) fits(ctx context.Context, action Action, content ScheduledContent, c ownedConnection, bare error, result *CrossResult) error {
	// First what the author has to do something about in any case.
	if err := c.usable(); err != nil {
		return err
	}
	if err := Software(c.Software).abilities().allow(action); err != nil {
		return err
	}
	if err := c.present().approved(action); err != nil {
		return err
	}
	if _, err := content.check(); err != nil {
		return err
	}
	if bare != nil {
		return bare
	}
	a, err := s.activeAccount(c.Connection)
	if err != nil {
		return err
	}
	result.Warnings = a.warnings(ctx, content.Post)
	if action == ActionConnectionPost {
		_, err = a.newNote(ctx, content.Post)
		return err
	}
	return a.checkPost(ctx, content.Post)
}

// CheckCrossPost says for each account whether it could post its note now,
// and what its server would show differently. The outcome is CrossNotSent or
// CrossRefused. Keys are not looked at.
func (s *Service) CheckCrossPost(ctx context.Context, actor Actor, p CrossPost, later bool) ([]CrossResult, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	connections, results, err := s.beginCross(ctx, actor, p.Targets)
	if err != nil {
		return nil, err
	}
	action := ActionConnectionPost
	if later {
		action = ActionConnectionSchedule
	}
	return results, s.checkCross(ctx, action, p, connections, results, nil)
}

// CrossPost has several accounts post a note at once. It never posts twice
// with one account for one key, and returns what became of each. If one of
// them could not post, none does, but for those that have done so before with
// the same key.
//
// An error means that nothing was sent.
//
// This goes on if ctx ends. The outcome of those that are not done by then is
// CrossSending; LookUpCrossPost tells it later.
func (s *Service) CrossPost(ctx context.Context, actor Actor, p CrossPost) ([]CrossResult, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	if err := p.checkKeys(); err != nil {
		return nil, err
	}
	connections, results, err := s.beginCross(ctx, actor, p.Targets)
	if err != nil {
		return nil, err
	}
	// Before anything that can refuse: an account that has posted, and was
	// disabled since, must not look as if it had not.
	known := make([]bool, len(results))
	for i, t := range p.Targets {
		if known[i], err = s.lookUpCross(ctx, t, p.contentFor(t).Post, &results[i]); err != nil {
			return nil, err
		}
	}
	each(len(results), func(i int) {
		if results[i].Outcome == CrossPosted && connections[i].usable() == nil {
			s.describePosted(ctx, actor, p, i, &results[i])
		}
	})
	if err := s.checkCross(ctx, ActionConnectionPost, p, connections, results, func(i int) bool { return known[i] }); err != nil {
		return nil, err
	}
	for i := range results {
		if !known[i] && results[i].Outcome == CrossRefused {
			return results, nil
		}
	}
	return s.sendCross(ctx, actor, p, results, known), nil
}

// describePosted reads a note that was posted before, as far as that is
// possible: its author has to know if others see it than they wanted.
func (s *Service) describePosted(ctx context.Context, actor Actor, p CrossPost, i int, result *CrossResult) {
	t := p.Targets[i]
	content := p.contentFor(t).Post
	keyHash, contentHash, err := submissionHashes(t.Key, content)
	if err != nil {
		return
	}
	_ = s.useConnection(ctx, actor, t.ConnectionID, ActionConnectionReadNote, func(ctx context.Context, a *activeAccount) error {
		posted, err := a.submitted(ctx, keyHash, contentHash, misskey.NewNote{Visibility: content.Visibility})
		if err == nil {
			result.Posted = posted
		}
		return err
	})
}

// sendCross posts what is not known to be posted. To one server it is one after the other.
func (s *Service) sendCross(ctx context.Context, actor Actor, p CrossPost, results []CrossResult, known []bool) []CrossResult {
	byServer := map[string][]int{}
	for i, r := range results {
		if !known[i] {
			byServer[r.Connection.Origin] = append(byServer[r.Connection.Origin], i)
			results[i].Outcome = CrossSending
		}
	}
	type done struct {
		i      int
		result CrossResult
	}
	outcomes := make(chan done, len(results))
	sending, waiting := context.WithoutCancel(ctx), 0
	until := time.Now().Add(crossPostBegins)
	for _, targets := range byServer {
		waiting += len(targets)
		first := make([]CrossResult, len(targets))
		for n, i := range targets {
			first[n] = results[i]
		}
		go func() {
			for n, i := range targets {
				result := first[n]
				if time.Now().After(until) {
					result.Outcome = CrossNotSent
				} else {
					t := p.Targets[i]
					result.submitted(s.Post(sending, actor, t.ConnectionID, t.Key, p.contentFor(t).Post))
				}
				outcomes <- done{i, result}
			}
		}()
	}
	for range waiting {
		select {
		case d := <-outcomes:
			results[d.i] = d.result
		case <-ctx.Done():
			return results
		}
	}
	return results
}

// CrossKey names what one account was asked to post.
type CrossKey struct {
	ConnectionID uuid.UUID
	Key          string
}

// LookUpCrossPost tells what became of keys, without asking a server or
// changing anything. CrossNotSent means that nothing was posted with a key
// so far. It can be on its way as long as somebody waits for the answer of
// CrossPost.
func (s *Service) LookUpCrossPost(ctx context.Context, actor Actor, keys []CrossKey) ([]CrossResult, error) {
	p := CrossPost{}
	for _, k := range keys {
		p.Targets = append(p.Targets, CrossTarget{ConnectionID: k.ConnectionID, Key: k.Key})
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	if err := p.checkKeys(); err != nil {
		return nil, err
	}
	_, results, err := s.beginCross(ctx, actor, p.Targets)
	if err != nil {
		return nil, err
	}
	for i, t := range p.Targets {
		if _, err := s.lookUpCross(ctx, t, nil, &results[i]); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// lookUpCross sets the result if the key of a target was used before, and
// returns whether it was. content is what is to be posted with it now, or
// nil.
func (s *Service) lookUpCross(ctx context.Context, t CrossTarget, content any, result *CrossResult) (bool, error) {
	keyHash := hashToken(config.NewSecret(t.Key))
	queries := db.New(s.pool)
	earlier, err := queries.GetSubmission(ctx, db.GetSubmissionParams{ConnectionID: t.ConnectionID, KeyHash: keyHash, Sending: sendingKnown})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for an earlier request: %w", err)
	}
	row, err := queries.FindScheduledPostByKey(ctx, db.FindScheduledPostByKeyParams{ConnectionID: t.ConnectionID, KeyHash: keyHash})
	switch {
	case err == nil:
		post, err := newScheduledPost(row, false)
		if err != nil {
			return false, err
		}
		result.Scheduled = &post
		if content == nil {
			result.Outcome = CrossScheduled
		} else {
			result.submitted(Posted{}, ErrAlreadyScheduled)
		}
		return true, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return false, fmt.Errorf("look for an earlier request: %w", err)
	}
	if content != nil {
		_, contentHash, err := submissionHashes(t.Key, content)
		if err != nil {
			return false, err
		}
		if !bytes.Equal(contentHash, earlier.ContentHash) {
			result.submitted(Posted{}, ErrKeyUsed)
			return true, nil
		}
	}
	switch {
	case earlier.NoteID != "":
		result.submitted(Posted{ID: earlier.NoteID}, nil)
	case earlier.Unknown:
		result.submitted(Posted{}, fmt.Errorf("an earlier request: %w", misskey.ErrOutcomeUnknown))
	default:
		result.submitted(Posted{}, ErrStillSending)
	}
	return true, nil
}
