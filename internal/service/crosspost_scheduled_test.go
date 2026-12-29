package service_test

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// scheduled in one go, for all three accounts.
func (c *crossing) plan(p service.CrossPost) []service.ScheduledPost {
	c.t.Helper()
	results, err := c.CrossSchedule(c.t.Context(), c.actor, inAnHour(), p)
	must(c.t, err)
	posts := []service.ScheduledPost{}
	for _, r := range results {
		if r.Outcome != planed {
			c.t.Fatalf("got %s, %v", r.Outcome, r.Err)
		}
		posts = append(posts, *r.Scheduled)
	}
	return posts
}

func (c *crossing) countScheduled() (n int) {
	c.scan(&n, "SELECT count(*) FROM scheduled_posts")
	return n
}

func TestCrossSchedule(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	own := ownWords
	p.Targets[2].Text = &own
	at := inAnHour()
	ids := map[uuid.UUID]bool{}
	var mu sync.Mutex
	var asking sync.WaitGroup
	for range 6 {
		asking.Go(func() {
			results, err := c.CrossSchedule(t.Context(), c.actor, at, p)
			if err != nil || !service.AllCross(results, planed) {
				t.Errorf("got %+v, %v", results, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, r := range results {
				ids[r.Scheduled.ID] = true
			}
		})
	}
	asking.Wait()
	if len(ids) != 3 || c.countScheduled() != 3 {
		t.Errorf("there are %d posts, and %d were told", c.countScheduled(), len(ids))
	}

	list, err := c.ListScheduled(t.Context(), c.actor, c.far.ID)
	must(t, err)
	if len(list.Waiting) != 1 || len(list.Waiting[0].Together) != 3 {
		t.Fatalf("got %+v", list)
	}
	for i, one := range list.Waiting[0].Together {
		want := []service.Connection{c.c, c.same, c.far}[i]
		if one.ConnectionID != want.ID || one.Address != want.Address() || one.OwnText != (i == 2) || one.State != service.ScheduledPending {
			t.Errorf("got %+v", one)
		}
	}
	// One that is alone belongs to nothing.
	if alone := c.schedule(c.c, at, public("x")); alone.CrossPostID != nil || c.now(alone).Together != nil {
		t.Errorf("got %+v", alone)
	}

	// Another time, or posting it now, is something else.
	wantOutcomes(t, "another time", must1(c.CrossSchedule(t.Context(), c.actor, at.Add(time.Minute), p)), unknown, unknown, unknown)
	wantOutcomes(t, "now", c.post(p), unknown, unknown, unknown)
	wantPosts(t, "nothing is posted", c.server)
}

// One account that cannot must not leave the others scheduled.
func TestCrossScheduleAllOrNone(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	none := func(what string, results []service.CrossResult, err error) {
		t.Helper()
		must(t, err)
		if service.AllCross(results, planed) || c.countScheduled() != 0 {
			t.Errorf("%s: got %+v, and %d posts", what, results, c.countScheduled())
		}
		var keys int
		c.scan(&keys, "SELECT count(*) FROM submissions WHERE connection_id <> $1", c.c.ID)
		if keys != 0 {
			t.Errorf("%s: %d keys are left", what, keys)
		}
	}
	c.other.SetLimits(5, 1<<20)
	results, err := c.CrossSchedule(t.Context(), c.actor, inAnHour(), c.all("too long"))
	none("too long", results, err)
	wantOutcomes(t, "too long", results, notSent, notSent, refused)

	// One was posted alone with its key.
	p := c.all("hey")
	_, err = c.Post(t.Context(), c.actor, c.c.ID, p.Targets[0].Key, public("hey"))
	must(t, err)
	results, err = c.CrossSchedule(t.Context(), c.actor, inAnHour(), p)
	none("one is posted", results, err)
	wantOutcomes(t, "one is posted", results, unknown, notSent, notSent)

	_, err = c.CrossSchedule(t.Context(), c.actor, time.Now().Add(-time.Hour), c.all("hey"))
	wantInputError(t, "in the past", err, "time", "past")

	_, err = c.DisableConnection(t.Context(), c.actor, c.far.ID)
	must(t, err)
	results, err = c.CrossSchedule(t.Context(), c.actor, inAnHour(), c.all("hey"))
	none("one is disabled", results, err)
	wantOutcomes(t, "one is disabled", results, notSent, notSent, refused)
}

// One of them was scheduled alone, and its answer got lost.
func TestCrossScheduleAfterOneAlone(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	at := inAnHour()
	post := public(bothTimes)
	post.RecipientIDs, post.FileIDs = []string{}, []string{}
	_, err := c.Schedule(t.Context(), c.actor, c.c.ID, p.Targets[0].Key, at, contentOf(post))
	must(t, err)
	results := must1(c.CrossSchedule(t.Context(), c.actor, at, p))
	wantOutcomes(t, "with others", results, unknown, notSent, notSent)
	wantError(t, "with others", results[0].Err, service.ErrAlreadyScheduled)
	if n := c.countScheduled(); n != 1 {
		t.Errorf("%d posts, want 1", n)
	}
}

func TestCrossScheduleCountsEach(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	c.exec(`INSERT INTO scheduled_posts (id, connection_id, key_hash, state, content, due_at, next_try_at)
		SELECT gen_random_uuid(), $1, n::text::bytea, 'failed', '{"post":{}}', now(), now() FROM generate_series(1, $2) AS n`,
		c.c.ID, service.MaxScheduled-2)
	_, err := c.CrossSchedule(t.Context(), c.actor, inAnHour(), c.all("three"))
	wantError(t, "one too many", err, service.ErrTooManyScheduled)
	if n := c.countScheduled(); n != service.MaxScheduled-2 {
		t.Errorf("%d posts", n)
	}
	results := must1(c.CrossSchedule(t.Context(), c.actor, inAnHour(), cross(public("two"), c.c, c.far)))
	wantOutcomes(t, "just enough", results, planed, planed)
}

// Several schedulers send each once, and one that fails holds up nobody.
func TestCrossScheduledArePostedOnce(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	c.other.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusBadGateway, After: true})
	posts := c.plan(c.all(bothTimes))
	for _, p := range posts {
		c.moveTo(p, time.Minute)
	}
	for range 3 {
		runScheduler(t, c.another())
	}
	c.wait("the first", posts[0], service.ScheduledPosted)
	c.wait("the second", posts[1], service.ScheduledPosted)
	c.wait("the third", posts[2], service.ScheduledUnknown)
	c.other.Fail("notes/create", misskeytest.FakeFailure{})
	c.settled()
	got := texts(c.server)
	slices.Sort(got)
	if !slices.Equal(got, []string{"ali: hello", "bo: hello"}) {
		t.Errorf("posted were %q", got)
	}
	if n := count(texts(c.other), "cat: hello"); n != 1 {
		t.Errorf("the one that is unknown was sent %d times", n)
	}
	together := c.now(posts[0]).Together
	if len(together) != 3 || together[0].NoteID == "" || together[2].State != service.ScheduledUnknown || together[2].Problem == "" {
		t.Errorf("got %+v", together)
	}
}

func (c *crossing) named(posts []service.ScheduledPost) []service.CrossScheduledPost {
	list := []service.CrossScheduledPost{}
	for _, p := range posts {
		list = append(list, service.CrossScheduledPost{ConnectionID: p.ConnectionID, ID: p.ID, Version: p.Version})
	}
	return list
}

func TestEditCrossScheduled(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	p.Targets[2].Files = []service.ScheduledFile{{ID: "f1", Name: "cat.png"}}
	posts := c.plan(p)
	at := inAnHour().Add(time.Hour)
	names := c.named(posts)
	own := ownWords
	names[1].Text = &own
	edit := func(names []service.CrossScheduledPost, text string) []service.CrossResult {
		t.Helper()
		return must1(c.EditCrossScheduled(t.Context(), c.actor, at, public(text), names))
	}
	results := edit(names, "new")
	wantOutcomes(t, "all", results, planed, planed, planed)
	for i, want := range []string{"new", ownWords, "new"} {
		now := c.now(posts[i])
		if now.Content.Post.Text != want || !now.At.Equal(at.Truncate(time.Microsecond)) || now.Version != 2 || now.Content.OwnText != (i == 1) || len(now.Together) != 3 {
			t.Errorf("got %+v", now)
		}
		posts[i] = now
	}
	if files := posts[2].Content; len(files.Files) != 1 || !slices.Equal(files.Post.FileIDs, []string{"f1"}) {
		t.Errorf("the files are gone: %+v", files)
	}

	// Somebody has seen an older version of one.
	results = edit(names, "old")
	wantOutcomes(t, "an older version", results, refused, refused, refused)
	wantError(t, "an older version", results[0].Err, service.ErrScheduledChanged)

	// One is out already: nothing changes, and then the rest can be changed.
	c.exec("UPDATE scheduled_posts SET state = 'posted', content = NULL WHERE id = $1", posts[0].ID)
	names = c.named(posts)
	results = edit(names, "late")
	wantOutcomes(t, "one is posted", results, refused, notSent, notSent)
	wantError(t, "one is posted", results[0].Err, service.ErrScheduledPosted)
	if got := c.now(posts[2]).Content.Post.Text; got != "new" {
		t.Errorf("another one was changed to %q", got)
	}
	wantOutcomes(t, "the rest", edit(names[1:], "late"), planed, planed)

	// Who changes a single one gives it a text of its own.
	now := c.now(posts[2])
	content := *now.Content
	content.Post.Text = "single"
	changed, err := c.EditScheduled(t.Context(), c.actor, c.far.ID, now.ID, now.Version, now.At, content)
	if err != nil || !changed.Content.OwnText {
		t.Errorf("got %+v, %v", changed, err)
	}

	// It is refused for all if it does not fit one, or an account is disabled.
	names = c.named([]service.ScheduledPost{c.now(posts[1]), changed})
	c.other.SetLimits(5, 1<<20)
	c.restart(c.guard, c.keyFile) // forgets the limits
	wantOutcomes(t, "too long for one", edit(names, "far too long"), notSent, refused)
	c.other.SetLimits(3000, 1<<20)
	c.restart(c.guard, c.keyFile)
	_, err = c.DisableConnection(t.Context(), c.actor, c.same.ID)
	must(t, err)
	wantOutcomes(t, "one is disabled", edit(names, "x"), refused, notSent)
	if got := c.now(changed).Content.Post.Text; got != "single" {
		t.Errorf("it was changed to %q", got)
	}
}

// Of one that is taken by the scheduler between looking and writing, the
// others stay as they were.
func TestEditCrossScheduledAgainstTheScheduler(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	for range 10 {
		posts := c.plan(c.all(bothTimes))
		for _, p := range posts {
			c.moveTo(p, 0)
		}
		stop := c.run()
		results, err := c.EditCrossScheduled(t.Context(), c.actor, inAnHour(), public("changed"), c.named(posts))
		must(t, err)
		changed := service.AllCross(results, planed)
		stop()
		for _, p := range posts {
			now := c.now(p)
			if changed != (now.Content != nil && now.Content.Post.Text == "changed") {
				t.Errorf("changed is %t, but one is %s: %+v", changed, now.State, now.Content)
			}
		}
		wantOutcomesOneOf(t, results, planed, refused, notSent)
		_, err = c.CancelCrossScheduled(t.Context(), c.actor, c.named([]service.ScheduledPost{c.now(posts[0]), c.now(posts[1]), c.now(posts[2])}))
		must(t, err)
	}
	for _, text := range append(texts(c.server), texts(c.other)...) {
		if strings.Contains(text, "changed") {
			t.Errorf("%q was posted before its time", text)
		}
	}
}

func wantOutcomesOneOf(t *testing.T, results []service.CrossResult, allowed ...service.CrossOutcome) {
	t.Helper()
	for _, r := range results {
		if !slices.Contains(allowed, r.Outcome) {
			t.Errorf("got %s, %v", r.Outcome, r.Err)
		}
	}
}

func TestCancelCrossScheduled(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	posts := c.plan(c.all(bothTimes))
	c.exec("UPDATE scheduled_posts SET state = 'sending' WHERE id = $1", posts[0].ID)
	// Also with an account that cannot be used.
	_, err := c.DisableConnection(t.Context(), c.actor, c.far.ID)
	must(t, err)
	results, err := c.CancelCrossScheduled(t.Context(), c.actor, c.named(posts))
	must(t, err)
	wantOutcomes(t, "one is too late", results, refused, planed, planed)
	wantError(t, "one is too late", results[0].Err, service.ErrScheduledSending)
	c.want("the second", posts[1], service.ScheduledCancelled, "")
	c.want("the third", posts[2], service.ScheduledCancelled, "")

	// Nobody decides by this about one that is unknown.
	c.exec("UPDATE scheduled_posts SET state = 'unknown' WHERE id = $1", posts[0].ID)
	results, err = c.CancelCrossScheduled(t.Context(), c.actor, c.named(posts[:1]))
	must(t, err)
	wantError(t, "unknown", results[0].Err, service.ErrScheduledUnknown)
}
