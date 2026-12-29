package service_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/authz"
	"mikao/internal/db"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// planned is a connected with a user, an account and a scheduler that runs
// on demand.
type planned struct {
	*connected
	owner service.User
	actor service.Actor
	c     service.Connection
	key   string
}

func newPlanned(t *testing.T) *planned {
	t.Helper()
	f := newConnected(t)
	owner := f.add("alice", authz.User)
	c, key := f.connect(owner, f.server, "ali")
	return &planned{f, owner, service.AsUser(owner.ID), c, key}
}

func contentOf(p service.Post) service.ScheduledContent { return service.ScheduledContent{Post: p} }

func inAnHour() time.Time { return time.Now().Add(time.Hour) }

func (p *planned) schedule(c service.Connection, at time.Time, post service.Post) service.ScheduledPost {
	p.t.Helper()
	made, err := p.Schedule(p.t.Context(), p.actor, c.ID, service.NewSubmissionKey(), at, contentOf(post))
	must(p.t, err)
	return made
}

// due schedules a post whose time was this long ago.
func (p *planned) due(c service.Connection, text string, ago time.Duration) service.ScheduledPost {
	p.t.Helper()
	made := p.schedule(c, inAnHour(), public(text))
	p.moveTo(made, ago)
	return made
}

func (p *planned) moveTo(made service.ScheduledPost, ago time.Duration) {
	p.t.Helper()
	p.exec("UPDATE scheduled_posts SET due_at = now() - $2::interval, next_try_at = now() - $2::interval WHERE id = $1", made.ID, ago)
}

func (p *planned) now(made service.ScheduledPost) service.ScheduledPost {
	p.t.Helper()
	got, err := p.GetScheduled(p.t.Context(), p.actor, made.ConnectionID, made.ID)
	must(p.t, err)
	return got
}

func (p *planned) want(what string, made service.ScheduledPost, state service.ScheduledState, problem service.ScheduleProblem) service.ScheduledPost {
	p.t.Helper()
	got := p.now(made)
	if got.State != state || got.Problem != problem {
		p.t.Errorf("%s: it is %s because of %q, want %s because of %q", what, got.State, got.Problem, state, problem)
	}
	finished := state == service.ScheduledPosted || state == service.ScheduledCancelled
	if (got.Content == nil) != finished {
		p.t.Errorf("%s: it is %s and has the content %+v", what, state, got.Content)
	}
	return got
}

func TestSchedule(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	at := inAnHour()
	content := service.ScheduledContent{
		Post: service.Post{
			Text: "hello\x00", Visibility: misskey.VisibilitySpecified, RecipientIDs: []string{"iduma"}, FileIDs: []string{"f1"},
			Poll: &service.PostPoll{Choices: []string{"a", "b"}, OpenFor: 60},
		},
		Files:      []service.ScheduledFile{{ID: "f1", Name: "sun.png", Description: "A sun", Sensitive: true}},
		Recipients: []service.ScheduledRecipient{{ID: "iduma", Username: "uma"}},
	}
	key := service.NewSubmissionKey()
	made, err := p.Schedule(t.Context(), p.actor, p.c.ID, key, at, content)
	must(t, err)
	got := p.want("new", made, service.ScheduledPending, "")
	if !got.At.Equal(at.Truncate(time.Microsecond)) || got.Version != 1 || fmt.Sprint(*got.Content.Post.Poll) != fmt.Sprint(*content.Post.Poll) ||
		got.Content.Post.Text != "hello\x00" || got.Content.Files[0] != content.Files[0] || got.Content.Recipients[0] != content.Recipients[0] {
		t.Errorf("got %+v", got)
	}

	// The answer got lost, or it was a double click.
	var asking sync.WaitGroup
	for range 5 {
		asking.Go(func() {
			again, err := p.Schedule(t.Context(), p.actor, p.c.ID, key, at, content)
			if err != nil || again.ID != made.ID {
				t.Errorf("again: got %+v, %v", again, err)
			}
		})
	}
	asking.Wait()
	// Also much later, and if it was changed since.
	p.exec("UPDATE submissions SET created_at = now() - interval '1 hour'")
	_, err = p.EditScheduled(t.Context(), p.actor, p.c.ID, made.ID, 1, at.Add(time.Hour), content)
	must(t, err)
	again, err := p.Schedule(t.Context(), p.actor, p.c.ID, key, at, content)
	if err != nil || again.ID != made.ID || again.Version != 2 {
		t.Errorf("after a change: got %+v, %v", again, err)
	}

	// The draft is not scheduled twice, nor posted as well.
	_, err = p.Schedule(t.Context(), p.actor, p.c.ID, key, at.Add(time.Minute), content)
	wantError(t, "another time", err, service.ErrAlreadyScheduled)
	_, err = p.Post(t.Context(), p.actor, p.c.ID, key, content.Post)
	wantError(t, "posting it", err, service.ErrAlreadyScheduled)
	_, err = p.Post(t.Context(), p.actor, p.c.ID, key+"x", public("now"))
	must(t, err)
	_, err = p.Schedule(t.Context(), p.actor, p.c.ID, key+"x", at, contentOf(public("now")))
	wantError(t, "a posted one", err, service.ErrKeyUsed)
	wantPosts(t, "scheduled", p.server, "ali: now")

	list, err := p.ListScheduled(t.Context(), p.actor, p.c.ID)
	if err != nil || len(list.Waiting) != 1 || len(list.Posted) != 0 {
		t.Errorf("got %+v, %v", list, err)
	}
}

// Ten requests with one key, and nothing that puts them in an order.
func TestScheduleOnceAtTheSameTime(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	key, at := service.NewSubmissionKey(), inAnHour()
	var asking sync.WaitGroup
	for i := range 10 {
		asking.Go(func() {
			var err error
			if i%2 == 0 {
				_, err = p.Schedule(t.Context(), p.actor, p.c.ID, key, at, contentOf(public("x")))
			} else {
				_, err = p.Post(t.Context(), p.actor, p.c.ID, key, public("x"))
			}
			for _, allowed := range []error{nil, service.ErrStillSending, service.ErrKeyUsed, service.ErrAlreadyScheduled} {
				if errors.Is(err, allowed) {
					return
				}
			}
			t.Error(err)
		})
	}
	asking.Wait()
	var scheduled int
	p.scan(&scheduled, "SELECT count(*) FROM scheduled_posts")
	if posted := len(p.server.Posts()); scheduled+posted != 1 {
		t.Errorf("%d scheduled and %d posted, want one in all", scheduled, posted)
	}
}

func TestScheduleRefuses(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	p.server.SetLimits(3, 0)
	schedule := func(at time.Time, c service.ScheduledContent) error {
		_, err := p.Schedule(t.Context(), p.actor, p.c.ID, service.NewSubmissionKey(), at, c)
		return err
	}
	wantInputError(t, "past", schedule(time.Now().Add(-6*time.Minute), contentOf(public("x"))), "time", "in the past")
	wantInputError(t, "far", schedule(time.Now().Add(400*24*time.Hour), contentOf(public("x"))), "time", "a year")
	// Somebody chose the current minute, and took a while.
	must(t, schedule(time.Now().Add(-4*time.Minute), contentOf(public("x"))))
	wantInputError(t, "empty", schedule(inAnHour(), contentOf(public(" "))), "text", "missing")
	wantInputError(t, "huge", schedule(inAnHour(), contentOf(public(strings.Repeat("x", 200<<10)))), "text", "too long")
	files := public("x")
	files.FileIDs = []string{"f1"}
	wantInputError(t, "without names", schedule(inAnHour(), contentOf(files)), "files", "not those")

	// What the server would refuse is said now and not at its time.
	wantInputError(t, "long", schedule(inAnHour(), contentOf(public("four"))), "text", "allows 3")
	reply := public("x")
	reply.ReplyID = "missing1"
	wantError(t, "reply to nothing", schedule(inAnHour(), contentOf(reply)), misskey.ErrNotFound)
	reply.ReplyID = p.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x", More: map[string]any{"visibility": "home"}})[0]
	wantInputError(t, "wider", schedule(inAnHour(), contentOf(reply)), "visibility", "wider")
	// But a server that is down does not keep anybody from planning.
	p.server.SetDown(true)
	must(t, schedule(inAnHour(), contentOf(reply)))
	p.server.SetDown(false)
}

func TestScheduledLimit(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	other, _ := p.connect(p.owner, p.other, "ali")
	first := p.schedule(p.c, inAnHour(), public("first"))
	p.exec(`INSERT INTO scheduled_posts (id, connection_id, key_hash, state, content, due_at, next_try_at)
		SELECT gen_random_uuid(), connection_id, sha256(i::text::bytea), 'failed', content, due_at, next_try_at
		FROM scheduled_posts, generate_series(1, $1) AS i`, service.MaxScheduled-2)
	p.schedule(other, inAnHour(), public("last"))
	schedule := func() error {
		_, err := p.Schedule(t.Context(), p.actor, other.ID, service.NewSubmissionKey(), inAnHour(), contentOf(public("too many")))
		return err
	}
	wantError(t, "all accounts together", schedule(), service.ErrTooManyScheduled)
	_, err := p.CancelScheduled(t.Context(), p.actor, p.c.ID, first.ID, 0)
	must(t, err)
	must(t, schedule())
}

func TestScheduledStates(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	ctx, id := t.Context(), p.c.ID
	states := map[string]error{
		"pending": service.ErrScheduledPending, "sending": service.ErrScheduledSending, "posted": service.ErrScheduledPosted,
		"failed": service.ErrScheduledFailed, "unknown": service.ErrScheduledUnknown, "cancelled": service.ErrScheduledCancelled,
	}
	for name, test := range map[string]struct {
		change func(post uuid.UUID, seen int64) error
		from   []string
		to     service.ScheduledState
	}{
		"edit": {func(post uuid.UUID, seen int64) error {
			_, err := p.EditScheduled(ctx, p.actor, id, post, seen, inAnHour(), contentOf(public("new")))
			return err
		}, []string{"pending", "failed"}, service.ScheduledPending},
		"cancel": {func(post uuid.UUID, seen int64) error {
			_, err := p.CancelScheduled(ctx, p.actor, id, post, seen)
			return err
		}, []string{"pending", "failed", "unknown"}, service.ScheduledCancelled},
		"retry": {func(post uuid.UUID, seen int64) error {
			_, err := p.RetryScheduled(ctx, p.actor, id, post, seen)
			return err
		}, []string{"failed"}, service.ScheduledPending},
		"was posted": {func(post uuid.UUID, seen int64) error {
			_, err := p.ResolveScheduled(ctx, p.actor, id, post, seen, true)
			return err
		}, []string{"unknown"}, service.ScheduledPosted},
		"was not posted": {func(post uuid.UUID, seen int64) error {
			_, err := p.ResolveScheduled(ctx, p.actor, id, post, seen, false)
			return err
		}, []string{"unknown"}, service.ScheduledPending},
	} {
		for state, refusal := range states {
			what := name + " " + state
			made := p.schedule(p.c, inAnHour(), public("old"))
			p.exec("UPDATE scheduled_posts SET state = $2, content = CASE WHEN $2 IN ('posted', 'cancelled') THEN NULL ELSE content END WHERE id = $1",
				made.ID, state)
			allowed := strings.Contains(" "+strings.Join(test.from, " ")+" ", " "+state+" ")
			if !allowed {
				wantError(t, what, test.change(made.ID, made.Version), refusal)
				if got := p.now(made); string(got.State) != state || got.Version != made.Version {
					t.Errorf("%s: it became %+v", what, got)
				}
				continue
			}
			wantError(t, what+", outdated", test.change(made.ID, made.Version+1), service.ErrScheduledChanged)
			must(t, test.change(made.ID, made.Version))
			got := p.want(what, made, test.to, "")
			if got.Version != made.Version+1 {
				t.Errorf("%s: the version is %d", what, got.Version)
			}
			if name == "edit" && got.Content.Post.Text != "new" {
				t.Errorf("%s: got %+v", what, got.Content)
			}
			// One that is unknown since a restore may be meant for next month.
			if late := time.Until(got.At); name == "retry" && late > 0 || name == "was not posted" && late < 50*time.Minute {
				t.Errorf("%s: it is due in %v", what, late)
			}
		}
	}

	// Its time is over, so it is sent now.
	made := p.due(p.c, "again", 5*time.Hour)
	p.exec("UPDATE scheduled_posts SET state = 'unknown' WHERE id = $1", made.ID)
	got, err := p.ResolveScheduled(ctx, p.actor, id, made.ID, 0, false)
	if err != nil || time.Since(got.At) > time.Minute {
		t.Errorf("got %+v, %v", got, err)
	}
	// Nobody has to wait for a scheduler that does not run.
	made = p.schedule(p.c, inAnHour(), public("cut off"))
	p.exec("UPDATE scheduled_posts SET state = 'sending', claim = gen_random_uuid(), claimed_at = now() - interval '3 minutes' WHERE id = $1", made.ID)
	p.want("abandoned", made, service.ScheduledUnknown, service.ProblemInterrupted)
	counts, err := p.CountScheduledProblems(ctx, p.actor)
	if err != nil || counts[id] == 0 {
		t.Errorf("got %v, %v", counts, err)
	}
	_, err = p.ResolveScheduled(ctx, p.actor, id, made.ID, made.Version, true)
	must(t, err)
}

// Nobody but the owner and the command line, not even the owner of another
// account or an administrator.
func TestScheduledPostsAreTheOwners(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	made := p.schedule(p.c, inAnHour(), public("a private thought"))
	second, _ := p.connect(p.owner, p.other, "ali")
	operations := func(actor service.Actor, id uuid.UUID) map[string]error {
		ctx, errs := t.Context(), map[string]error{}
		_, errs["schedule"] = p.Schedule(ctx, actor, id, service.NewSubmissionKey(), inAnHour(), contentOf(public("x")))
		_, errs["list"] = p.ListScheduled(ctx, actor, id)
		_, errs["get"] = p.GetScheduled(ctx, actor, id, made.ID)
		_, _, _, errs["composer"] = p.ReadScheduledComposer(ctx, actor, id, made.ID)
		_, errs["edit"] = p.EditScheduled(ctx, actor, id, made.ID, 0, inAnHour(), contentOf(public("x")))
		_, errs["cancel"] = p.CancelScheduled(ctx, actor, id, made.ID, 0)
		_, errs["retry"] = p.RetryScheduled(ctx, actor, id, made.ID, 0)
		_, errs["resolve"] = p.ResolveScheduled(ctx, actor, id, made.ID, 0, true)
		return errs
	}
	for _, role := range authz.Roles {
		stranger := p.add("x"+string(role), role)
		for name, err := range operations(service.AsUser(stranger.ID), p.c.ID) {
			wantError(t, string(role)+": "+name, err, service.ErrNotFound)
		}
	}
	// Through another account of the owner it does not exist either.
	for name, err := range operations(p.actor, second.ID) {
		if name != "schedule" && name != "list" {
			wantError(t, "another account: "+name, err, service.ErrNotFound)
		}
	}
	if got := p.want("untouched", made, service.ScheduledPending, ""); got.Version != 1 {
		t.Errorf("got %+v", got)
	}

	operations(commandLine, p.c.ID)
	var log string
	p.scan(&log, "SELECT string_agg(action || details::text, ' ') FROM audit_log WHERE actor_kind = 'command_line'")
	for _, action := range []string{"schedule", "read_scheduled", "edit_scheduled", "cancel_scheduled", "retry_scheduled", "resolve_scheduled"} {
		if !strings.Contains(log, "connection."+action+"{") && action != "retry_scheduled" {
			t.Errorf("%s is not recorded", action)
		}
	}
	p.scan(&log, "SELECT string_agg(a::text, ' ') FROM audit_log a")
	if strings.Contains(log, "private") {
		t.Error("the audit log has the text")
	}
}

func TestScheduledPostsOfAnUnusableConnection(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	made := []service.ScheduledPost{}
	for range 3 {
		made = append(made, p.schedule(p.c, inAnHour(), public("x")))
	}
	p.disable(p.actor, p.c)
	ctx, id := t.Context(), p.c.ID
	list, err := p.ListScheduled(ctx, p.actor, id)
	if err != nil || len(list.Waiting) != 3 {
		t.Errorf("got %+v, %v", list, err)
	}
	_, err = p.CancelScheduled(ctx, p.actor, id, made[0].ID, 0)
	must(t, err)
	p.exec("UPDATE scheduled_posts SET state = 'unknown' WHERE id = $1", made[1].ID)
	_, err = p.ResolveScheduled(ctx, p.actor, id, made[1].ID, 0, false)
	wantError(t, "sending it again", err, service.ErrDisabled)
	_, err = p.ResolveScheduled(ctx, p.actor, id, made[1].ID, 0, true)
	must(t, err)
	p.exec("UPDATE scheduled_posts SET state = 'failed' WHERE id = $1", made[2].ID)
	_, err = p.RetryScheduled(ctx, p.actor, id, made[2].ID, 0)
	wantError(t, "trying again", err, service.ErrDisabled)
	_, err = p.EditScheduled(ctx, p.actor, id, made[2].ID, 0, inAnHour(), contentOf(public("x")))
	wantError(t, "changing it", err, service.ErrDisabled)
}

func TestScheduledPostsGoWithTheirConnection(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	p.schedule(p.c, inAnHour(), public("x"))
	recorded := func() (n string) {
		p.scan(&n, "SELECT details->>'scheduled_posts' FROM audit_log ORDER BY id DESC LIMIT 1")
		return n
	}
	left := func() (n int) {
		p.scan(&n, "SELECT count(*) FROM scheduled_posts")
		return n
	}
	_, err := p.RemoveConnection(t.Context(), p.actor, p.c.ID)
	must(t, err)
	if left() != 0 || recorded() != "1" {
		t.Errorf("%d are left, and %s were recorded", left(), recorded())
	}
	again, _ := p.connect(p.owner, p.server, "ali")
	p.schedule(again, inAnHour(), public("x"))
	p.schedule(again, inAnHour(), public("y"))
	_, err = p.DeleteUser(t.Context(), commandLine, p.owner.ID)
	must(t, err)
	if left() != 0 || recorded() != "2" {
		t.Errorf("%d are left, and %s were recorded", left(), recorded())
	}
}

// What a post was about can be gone when somebody wants to change it. The
// text must not be lost with it.
func TestReadScheduledComposer(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	target := p.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "a question"})[0]
	reply := public("an answer")
	reply.ReplyID = target
	made := p.schedule(p.c, inAnHour(), reply)
	read := func() (service.Composer, bool, error) {
		got, composer, gone, err := p.ReadScheduledComposer(t.Context(), p.actor, p.c.ID, made.ID)
		if err == nil && got.Content.Post.Text != "an answer" {
			t.Errorf("got %+v", got)
		}
		return composer, gone, err
	}
	composer, gone, err := read()
	if err != nil || gone || composer.Target == nil || composer.Target.Note.ID != target {
		t.Errorf("got %+v, %v, %v", composer, gone, err)
	}
	p.server.Fail("notes/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	_, _, err = read()
	wantError(t, "a server that is down", err, misskey.ErrUnavailable)
	p.server.Fail("notes/show", misskeytest.FakeFailure{})
	p.server.DeleteNote(target)
	composer, gone, err = read()
	if err != nil || !gone || composer.Target != nil {
		t.Errorf("got %+v, %v, %v", composer, gone, err)
	}
}

func TestCleanUpForgetsFinishedScheduledPosts(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	for _, state := range []string{"pending", "failed", "unknown", "posted", "cancelled"} {
		made := p.schedule(p.c, inAnHour(), public("x"))
		p.exec(`UPDATE scheduled_posts SET state = $2, changed_at = now() - interval '8 days',
			content = CASE WHEN $2 IN ('posted', 'cancelled') THEN NULL ELSE content END WHERE id = $1`, made.ID, state)
	}
	recent := p.schedule(p.c, inAnHour(), public("x"))
	_, err := p.CancelScheduled(t.Context(), p.actor, p.c.ID, recent.ID, 0)
	must(t, err)
	must(t, p.CleanUp(t.Context()))
	var left string
	p.scan(&left, "SELECT string_agg(state, ' ' ORDER BY state) FROM scheduled_posts")
	if left != "cancelled failed pending unknown" {
		t.Errorf("left are %s", left)
	}
}

// Whoever asks again to post a draft that waits must not post it now, however
// long ago it was scheduled.
func TestCleanUpKeepsTheKeysOfScheduledPosts(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	key, at := service.NewSubmissionKey(), time.Now().Add(30*24*time.Hour)
	schedule := func() (service.ScheduledPost, error) {
		return p.Schedule(t.Context(), p.actor, p.c.ID, key, at, contentOf(public("x")))
	}
	made, err := schedule()
	must(t, err)
	p.exec("UPDATE submissions SET created_at = now() - interval '8 days'")
	must(t, p.CleanUp(t.Context()))

	_, err = p.Post(t.Context(), p.actor, p.c.ID, key, public("x"))
	wantError(t, "posting it", err, service.ErrAlreadyScheduled)
	wantPosts(t, "it waits", p.server)
	again, err := schedule()
	if err != nil || again.ID != made.ID {
		t.Errorf("scheduling it again: got %v, %v", again.ID, err)
	}

	// Once the post is forgotten, so is its key.
	_, err = p.CancelScheduled(t.Context(), p.actor, p.c.ID, made.ID, 0)
	must(t, err)
	p.exec("UPDATE scheduled_posts SET changed_at = now() - interval '8 days'")
	must(t, p.CleanUp(t.Context()))
	must(t, p.CleanUp(t.Context()))
	var left int
	p.scan(&left, "SELECT count(*) FROM submissions")
	if left != 0 {
		t.Errorf("%d keys are left", left)
	}
}

// between calls something after the first question to the database.
type between struct {
	db.DBTX
	call func()
}

func (b *between) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	row := b.DBTX.QueryRow(ctx, sql, args...)
	if b.call == nil {
		return row
	}
	// The question is asked before Scan already.
	call := b.call
	b.call = nil
	call()
	return row
}

// The same request is committed between two questions about it.
func TestScheduleSeesTheSameRequest(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	at, key, content := inAnHour(), service.NewSubmissionKey(), contentOf(public("hello"))
	queries := db.New(&between{p.pool, func() {
		_, err := p.Schedule(t.Context(), p.actor, p.c.ID, key, at, content)
		must(t, err)
	}})
	found, err := service.EarlierSchedule(t.Context(), queries, p.c.ID, key, at, content)
	if !found || err != nil {
		t.Errorf("got %t, %v", found, err)
	}
}
