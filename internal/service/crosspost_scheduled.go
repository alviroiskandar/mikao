package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/db"
)

// A cross post for later becomes a scheduled post for each account, all in one
// transaction. From then on each is on its own: the scheduler does not know
// that they belong together, so none waits for another one or repeats it.

// ScheduledTogether is one of the posts that were scheduled together.
type ScheduledTogether struct {
	ID           uuid.UUID
	ConnectionID uuid.UUID
	Address      string
	State        ScheduledState
	At           time.Time
	Version      int64
	Problem      ScheduleProblem
	NoteID       string
	OwnText      bool
	// Text is what it posts, or empty once it was posted or cancelled.
	Text string
}

// addTogether completes posts of accounts that the actor may use. The posts of
// a group all belong to the same user.
func (s *Service) addTogether(ctx context.Context, lists ...[]ScheduledPost) error {
	var groups []uuid.UUID
	for _, list := range lists {
		for _, p := range list {
			if p.CrossPostID != nil {
				groups = append(groups, *p.CrossPostID)
			}
		}
	}
	if len(groups) == 0 {
		return nil
	}
	rows, err := db.New(s.pool).ListTogether(ctx, db.ListTogetherParams{CrosspostIds: groups, Sending: sendingKnown})
	if err != nil {
		return fmt.Errorf("list posts that were scheduled together: %w", err)
	}
	together := map[uuid.UUID][]ScheduledTogether{}
	for _, row := range rows {
		p, err := newScheduledPost(row.ScheduledPost, row.Abandoned)
		if err != nil {
			return err
		}
		one := ScheduledTogether{
			ID: p.ID, ConnectionID: p.ConnectionID, Address: address(row.Username, row.Host),
			State: p.State, At: p.At, Version: p.Version, Problem: p.Problem, NoteID: p.NoteID,
		}
		if p.Content != nil {
			one.OwnText, one.Text = p.Content.OwnText, p.Content.Post.Text
		}
		together[*p.CrossPostID] = append(together[*p.CrossPostID], one)
	}
	for _, list := range lists {
		for i := range list {
			if group := list[i].CrossPostID; group != nil {
				list[i].Together = together[*group]
			}
		}
	}
	return nil
}

// CrossSchedule has several accounts post a note at a time. All of their posts
// are scheduled or none is. Whoever asks again with the same keys gets those
// that were scheduled the first time, as they are now.
//
// If the outcome of all is CrossScheduled, they are. Otherwise nothing was
// scheduled now; the results say for which accounts it cannot be.
func (s *Service) CrossSchedule(ctx context.Context, actor Actor, at time.Time, p CrossPost) ([]CrossResult, error) {
	if err := p.check(); err != nil {
		return nil, err
	}
	if err := p.checkKeys(); err != nil {
		return nil, err
	}
	at = at.Truncate(time.Microsecond) // as PostgreSQL has it
	connections, results, err := s.beginCross(ctx, actor, p.Targets)
	if err != nil {
		return nil, err
	}
	requests := make([]scheduleRequest, len(results))
	encoded := make([][]byte, len(results))
	contents := p.contents(connections)
	for i, t := range p.Targets {
		if encoded[i], err = contents[i].check(); err != nil {
			results[i].fails(err)
			continue
		}
		requests[i] = newScheduleRequest(t.ConnectionID, t.Key, at, encoded[i])
	}
	if someRefused(results) {
		return results, nil
	}

	// Before anything else can fail, as for Schedule.
	// The same request may be writing them at this moment.
	var found bool
	owner := connections[0].OwnerID
	err = s.transaction(ctx, pgx.ReadWrite, func(q *db.Queries) (err error) {
		if err := q.LockNewScheduledPosts(ctx, owner); err != nil {
			return fmt.Errorf("lock the user's new scheduled posts: %w", err)
		}
		found, err = earlierCross(ctx, q, requests, results)
		return err
	})
	if found || err != nil || someRefused(results) {
		return results, err
	}
	if err := CheckScheduleTime(at); err != nil {
		return nil, err
	}
	// The keys go with what was asked for, not with what is stored.
	stored, err := s.checkCross(ctx, crossCheck{action: ActionConnectionSchedule, at: &at, uploaded: true}, p, connections, results)
	if err != nil {
		return nil, err
	}
	if someRefused(results) {
		return results, nil
	}
	return results, s.changeCross(ctx, actor, results, func(op *operation) error {
		for _, i := range inOrder(p.Targets) {
			c, err := op.shareConnection(ctx, p.Targets[i].ConnectionID)
			if err != nil {
				return err
			}
			if err := c.usable(); err != nil {
				results[i].fails(err)
				return errCrossRefused
			}
			if actor.kind == KindCommandLine {
				if err := op.record(ctx, ActionConnectionSchedule, &c.ID, c.address(), c.details()); err != nil {
					return err
				}
			}
		}
		// Others that are made at the same time have to count.
		if err := op.LockNewScheduledPosts(ctx, owner); err != nil {
			return fmt.Errorf("lock the user's new scheduled posts: %w", err)
		}
		found, err := earlierCross(ctx, op.Queries, requests, results)
		if found || err != nil {
			return err
		}
		if someRefused(results) {
			return errCrossRefused
		}
		n, err := op.CountScheduledPostsOf(ctx, owner)
		if err != nil {
			return fmt.Errorf("count the scheduled posts: %w", err)
		}
		if n+int64(len(results)) > MaxScheduled {
			return ErrTooManyScheduled
		}
		return op.createCross(ctx, at, requests, stored, results)
	})
}

func (op *operation) createCross(ctx context.Context, at time.Time, requests []scheduleRequest, encoded [][]byte, results []CrossResult) error {
	made := make([]ScheduledPost, len(requests))
	ids := make([]uuid.UUID, len(requests))
	for i, r := range requests {
		claimed, err := op.ClaimSubmission(ctx, db.ClaimSubmissionParams{ConnectionID: r.connectionID, KeyHash: r.keyHash, ContentHash: r.contentHash})
		if err != nil {
			return fmt.Errorf("remember the key of a scheduled post: %w", err)
		}
		if claimed == 0 { // Posted at this moment.
			results[i].submitted(Posted{}, ErrStillSending)
			return errCrossRefused
		}
		row, err := op.CreateScheduledPost(ctx, db.CreateScheduledPostParams{
			ID: uuid.NewV7(), ConnectionID: r.connectionID, KeyHash: r.keyHash, Content: encoded[i], DueAt: at,
		})
		if err != nil {
			return fmt.Errorf("write the scheduled post: %w", err)
		}
		if made[i], err = newScheduledPost(row, false); err != nil {
			return err
		}
		ids[i] = row.ID
	}
	if len(ids) > 1 {
		group := uuid.NewV7()
		if err := op.SetCrosspostOf(ctx, db.SetCrosspostOfParams{CrosspostID: group, Ids: ids}); err != nil {
			return fmt.Errorf("write that posts belong together: %w", err)
		}
		for i := range made {
			made[i].CrossPostID = &group
		}
	}
	for i := range results {
		results[i].Outcome, results[i].Scheduled = CrossScheduled, &made[i]
	}
	return nil
}

// errCrossRefused undoes an operation on several posts. The results say why.
var errCrossRefused = errors.New("not possible for one of the accounts")

// changeCross runs an operation on several posts. If it returns
// errCrossRefused, nothing is changed, which is no error of its own.
func (s *Service) changeCross(ctx context.Context, actor Actor, results []CrossResult, run func(*operation) error) error {
	err := s.change(ctx, actor, run)
	if !errors.Is(err, errCrossRefused) {
		return err
	}
	for i := range results {
		if results[i].Outcome == CrossScheduled {
			results[i].Outcome, results[i].Scheduled = CrossNotSent, nil
		}
	}
	return nil
}

// inOrder returns the places of targets in the order of their connections.
// Whoever locks several has to do that in one order, or two block each other.
func inOrder(targets []CrossTarget) []int {
	places := make([]int, len(targets))
	for i := range places {
		places[i] = i
	}
	slices.SortFunc(places, func(a, b int) int {
		return cmp.Compare(targets[a].ConnectionID.String(), targets[b].ConnectionID.String())
	})
	return places
}

// someRefused reports whether something is in the way for one of the accounts.
func someRefused(results []CrossResult) bool {
	return slices.ContainsFunc(results, func(r CrossResult) bool {
		return r.Outcome != CrossNotSent && r.Outcome != CrossScheduled
	})
}

// earlierCross looks for the posts that the same request has scheduled before,
// and reports whether there are all of them. If there are only some, the
// results say so: another request has used their keys.
func earlierCross(ctx context.Context, q *db.Queries, requests []scheduleRequest, results []CrossResult) (bool, error) {
	posts := make([]*ScheduledPost, len(requests))
	n := 0
	for i, r := range requests {
		row, found, err := r.earlier(ctx, q)
		switch {
		case errors.Is(err, ErrStillSending), errors.Is(err, ErrKeyUsed), errors.Is(err, ErrAlreadyScheduled):
			results[i].submitted(Posted{}, err)
		case err != nil:
			return false, err
		case found:
			p, err := newScheduledPost(row, false)
			if err != nil {
				return false, err
			}
			posts[i] = &p
			n++
		}
	}
	for i, p := range posts {
		switch {
		case p == nil:
		case n == len(posts):
			results[i].Outcome, results[i].Scheduled = CrossScheduled, p
		default:
			results[i].submitted(Posted{}, ErrAlreadyScheduled)
		}
	}
	return n == len(posts), nil
}

// CrossScheduledPost names a scheduled post that is changed with others.
type CrossScheduledPost struct {
	ConnectionID uuid.UUID
	ID           uuid.UUID
	// Version is the one that the actor has seen, or 0 if it does not matter.
	Version int64
	// Text is a text for this account alone, or nil for the common one.
	Text *string
}

// EditCrossScheduled gives several scheduled posts a new content and time. All
// are changed or none is: if one of them is being sent, was posted or has
// changed, the results say so, and their author decides about the others.
//
// Files stay as they are. They belong to one account, and EditScheduled
// changes them.
func (s *Service) EditCrossScheduled(ctx context.Context, actor Actor, at time.Time, post Post, posts []CrossScheduledPost) ([]CrossResult, error) {
	p := CrossPost{Post: post}
	for _, one := range posts {
		p.Targets = append(p.Targets, CrossTarget{ConnectionID: one.ConnectionID, Text: one.Text})
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	at = at.Truncate(time.Microsecond)
	connections, results, err := s.beginCross(ctx, actor, p.Targets)
	if err != nil {
		return nil, err
	}
	versions := make([]int64, len(posts))
	checkTime := false
	for i, one := range posts {
		// First, so that nobody corrects what was posted already.
		now, err := s.getScheduled(ctx, one.ConnectionID, one.ID)
		if err != nil {
			return nil, err
		}
		if err := now.allows(one.Version, editable...); err != nil {
			results[i].fails(err)
			results[i].Scheduled = &now
			continue
		}
		versions[i] = now.Version
		p.Targets[i].Files = now.Content.Files
		checkTime = checkTime || !at.Equal(now.At) || now.State != ScheduledPending
	}
	if someRefused(results) {
		return results, nil
	}
	if checkTime {
		if err := CheckScheduleTime(at); err != nil {
			return nil, err
		}
	}
	stored, err := s.checkCross(ctx, crossCheck{action: ActionConnectionEditScheduled, at: &at, uploaded: true}, p, connections, results)
	if err != nil {
		return nil, err
	}
	if someRefused(results) {
		return results, nil
	}
	return results, s.changeCross(ctx, actor, results, func(op *operation) error {
		for _, i := range inOrder(p.Targets) {
			c, err := op.shareConnection(ctx, p.Targets[i].ConnectionID)
			if err != nil {
				return err
			}
			if err := c.usable(); err != nil {
				results[i].fails(err)
				return errCrossRefused
			}
			if actor.kind == KindCommandLine {
				if err := op.record(ctx, ActionConnectionEditScheduled, &c.ID, c.address(), c.details()); err != nil {
					return err
				}
			}
			changed, err := op.changeScheduled(ctx, c, posts[i].ID, func(_ ownedConnection, now ScheduledPost, row *db.ChangeScheduledPostParams) error {
				row.State, row.DueAt, row.Content = string(ScheduledPending), at, stored[i]
				// The files are those of this version.
				return now.allows(versions[i], editable...)
			})
			if isScheduledState(err) {
				results[i].fails(err)
				return errCrossRefused
			}
			if err != nil {
				return err
			}
			results[i].Outcome, results[i].Scheduled = CrossScheduled, &changed
		}
		return nil
	})
}

// isScheduledState reports whether an error is one of ScheduledPost.allows.
func isScheduledState(err error) bool {
	return slices.ContainsFunc([]error{
		ErrScheduledPending, ErrScheduledSending, ErrScheduledPosted, ErrScheduledFailed,
		ErrScheduledUnknown, ErrScheduledCancelled, ErrScheduledChanged,
	}, func(state error) bool { return errors.Is(err, state) })
}

// CancelCrossScheduled cancels those of several scheduled posts that still
// wait or have failed, whatever became of the others: whoever wants to stop
// them is not helped if one that is too late keeps the rest going. The results
// say which could not be cancelled. One of which nobody knows whether it was
// posted stays for its author to decide.
func (s *Service) CancelCrossScheduled(ctx context.Context, actor Actor, posts []CrossScheduledPost) ([]CrossResult, error) {
	p := CrossPost{}
	for _, one := range posts {
		p.Targets = append(p.Targets, CrossTarget{ConnectionID: one.ConnectionID})
	}
	if err := p.check(); err != nil {
		return nil, err
	}
	_, results, err := s.beginCross(ctx, actor, p.Targets)
	if err != nil {
		return nil, err
	}
	// Once it has begun, it goes on for all.
	ctx, cancel := detached(ctx)
	defer cancel()
	each(len(results), func(i int) {
		one := posts[i]
		_, err := s.beginUse(ctx, actor, one.ConnectionID, ActionConnectionCancelScheduled, inAnyState)
		if err == nil {
			var cancelled ScheduledPost
			cancelled, err = s.changeScheduled(ctx, actor, one.ConnectionID, one.ID, func(_ ownedConnection, now ScheduledPost, row *db.ChangeScheduledPostParams) error {
				row.State, row.Content = string(ScheduledCancelled), nil
				return now.allows(one.Version, ScheduledPending, ScheduledFailed)
			})
			results[i].Outcome, results[i].Scheduled = CrossScheduled, &cancelled
		}
		if err != nil {
			results[i].Scheduled = nil
			results[i].fails(err)
		}
	})
	return results, nil
}
