package service_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskeytest"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// run starts a scheduler, which the function it returns stops.
func (p *planned) run() (stop func()) {
	return runScheduler(p.t, p.Service)
}

func runScheduler(t *testing.T, s *service.Service) (stop func()) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.RunScheduler(ctx, 10*time.Millisecond, slog.New(slog.DiscardHandler))
	}()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

// another is a mikao of its own on the same database.
func (p *planned) another() *service.Service {
	return service.New(p.pool, password.New(cheap, 4), service.WithMisskey(p.guard, secret.NewKeyring(p.keyFile)))
}

// wait returns once a post has a state.
func (p *planned) wait(what string, made service.ScheduledPost, state service.ScheduledState) {
	p.t.Helper()
	p.until(what+" is "+string(state), func() bool { return p.now(made).State == state })
}

func (p *planned) until(what string, is func() bool) {
	p.t.Helper()
	for end := time.Now().Add(20 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			p.t.Fatalf("waited too long until %s", what)
		}
	}
}

// settled runs a scheduler until a post that is due after all others was
// posted with another account. So it has looked at the others too.
func (p *planned) settled() {
	p.t.Helper()
	marker, _ := p.connect(p.owner, p.other, fmt.Sprintf("m%d", time.Now().UnixNano()))
	stop := p.run()
	for range 2 {
		p.wait("the marker", p.due(marker, "marker", 0), service.ScheduledPosted)
	}
	p.until("nothing is prepared", func() bool {
		var n int
		p.scan(&n, "SELECT count(*) FROM scheduled_posts WHERE state = 'pending' AND claim IS NOT NULL")
		return n == 0
	})
	stop()
}

func TestSchedulerPosts(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	target := p.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "a question"})[0]
	reply := public("an answer")
	reply.ReplyID, reply.CW = target, "careful"
	reply.Poll = &service.PostPoll{Choices: []string{"a", "b"}, OpenFor: 3600}
	made := p.schedule(p.c, inAnHour(), reply)
	later := p.schedule(p.c, inAnHour(), public("later"))
	p.settled()
	wantPosts(t, "too early", p.server)
	p.moveTo(made, time.Second)
	p.settled()

	got := p.want("due", made, service.ScheduledPosted, "")
	posts := p.server.Posts()
	if len(posts) != 1 || posts[0].ID != got.NoteID || posts[0].ReplyID != target || posts[0].CW != "careful" {
		t.Fatalf("got %+v and %+v", got, posts)
	}
	// The poll is open for that long after the note was posted.
	if left := time.Until(time.UnixMilli(*posts[0].Poll.ExpiresAt)); left < 55*time.Minute || left > time.Hour {
		t.Errorf("the poll ends in %v", left)
	}
	p.want("not due", later, service.ScheduledPending, "")
	var stored string
	p.scan(&stored, "SELECT string_agg(s::text, ' ') FROM scheduled_posts s")
	if strings.Contains(stored, "an answer") {
		t.Errorf("the text is still there: %s", stored)
	}
	list, err := p.ListScheduled(t.Context(), p.actor, p.c.ID)
	if err != nil || len(list.Waiting) != 1 || len(list.Posted) != 1 || list.Posted[0].NoteID != got.NoteID {
		t.Errorf("got %+v, %v", list, err)
	}
}

func TestSeveralSchedulersPostOnce(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	want := []string{}
	var made []service.ScheduledPost
	for account := range 4 {
		name := fmt.Sprintf("a%d", account)
		c, _ := p.connect(p.owner, p.server, name)
		for i := range 10 {
			text := fmt.Sprintf("%d", i)
			made = append(made, p.due(c, text, time.Minute))
			want = append(want, name+": "+text)
		}
	}
	for range 4 {
		runScheduler(t, p.another())
	}
	for _, post := range made {
		p.wait("a post", post, service.ScheduledPosted)
	}
	got := texts(p.server)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("posted were %q", got)
	}
}

// The posts of an account appear in their order.
func TestSchedulerKeepsTheOrder(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	var want []string
	for i := range 8 {
		p.due(p.c, fmt.Sprint(i), time.Duration(20-i)*time.Second)
		want = append(want, fmt.Sprintf("ali: %d", i))
	}
	p.run()
	p.until("all are posted", func() bool { return len(p.server.Posts()) == 8 })
	wantPosts(t, "in order", p.server, want...)
}

// forbidding has what the owner or an administrator can do to a post, with
// what becomes of it if nothing was sent.
func (p *planned) forbidding() map[string]func(made service.ScheduledPost) error {
	ctx := p.t.Context()
	return map[string]func(service.ScheduledPost) error{
		"edit": func(made service.ScheduledPost) error {
			_, err := p.EditScheduled(ctx, p.actor, p.c.ID, made.ID, made.Version, inAnHour(), contentOf(public("other")))
			return err
		},
		"cancel": func(made service.ScheduledPost) error {
			_, err := p.CancelScheduled(ctx, p.actor, p.c.ID, made.ID, made.Version)
			return err
		},
		"disable": func(service.ScheduledPost) error {
			_, err := p.DisableConnection(ctx, p.actor, p.c.ID)
			return err
		},
		"disable by an administrator": func(service.ScheduledPost) error {
			_, err := p.DisableConnection(ctx, commandLine, p.c.ID)
			return err
		},
		"remove": func(service.ScheduledPost) error {
			_, err := p.RemoveConnection(ctx, p.actor, p.c.ID)
			return err
		},
		"disable the user": func(service.ScheduledPost) error {
			_, err := p.DisableUser(ctx, commandLine, p.owner.ID)
			return err
		},
		"delete the user": func(service.ScheduledPost) error {
			_, err := p.DeleteUser(ctx, commandLine, p.owner.ID)
			return err
		},
	}
}

// Everything that forbids a post before it is sent wins, even while the
// scheduler prepares it.
func TestForbiddenWhilePreparing(t *testing.T) {
	t.Parallel()
	for name := range (&planned{connected: &connected{fixture: &fixture{t: t}}}).forbidding() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPlanned(t)
			reply := public("wrong")
			reply.ReplyID = p.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x"})[0]
			made := p.schedule(p.c, inAnHour(), reply)
			p.moveTo(made, time.Second)
			forbidden := make(chan error, 1)
			p.server.Before("notes/show", func() { forbidden <- p.forbidding()[name](made) })
			stop := p.run()
			must(t, <-forbidden)
			stop()
			wantPosts(t, name, p.server)
			var state string
			p.scan(&state, "SELECT coalesce(max(state), 'gone') FROM scheduled_posts")
			want := map[string]string{"cancel": "cancelled", "remove": "gone", "delete the user": "gone"}[name]
			if want == "" {
				want = "pending"
			}
			if state != want {
				t.Errorf("it is %s, want %s", state, want)
			}
		})
	}
}

// Once it is being sent, the owner is told so, and what happens to the
// account cannot make mikao send it again.
func TestForbiddenWhileSending(t *testing.T) {
	t.Parallel()
	for name := range (&planned{connected: &connected{fixture: &fixture{t: t}}}).forbidding() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPlanned(t)
			made := p.due(p.c, "sent", time.Second)
			forbidden := make(chan error, 1)
			p.server.Before("notes/create", func() { forbidden <- p.forbidding()[name](made) })
			stop := p.run()
			err := <-forbidden
			stop()
			posted, state := 1, ""
			p.scan(&state, "SELECT coalesce(max(state), 'gone') FROM scheduled_posts")
			switch name {
			case "edit", "cancel":
				wantError(t, name, err, service.ErrScheduledSending)
				if state != "posted" {
					t.Errorf("it is %s", state)
				}
			case "remove", "delete the user":
				must(t, err)
				posted = 0 // The key was revoked before the server took it.
				if state != "gone" {
					t.Errorf("it is %s", state)
				}
			default:
				must(t, err)
				if state != "posted" {
					t.Errorf("it is %s", state)
				}
			}
			if n := len(p.server.Posts()); n != posted {
				t.Errorf("%d notes, want %d", n, posted)
			}
		})
	}
}

func TestSchedulerOutcomes(t *testing.T) {
	t.Parallel()
	const create = "notes/create"
	for name, test := range map[string]struct {
		endpoint string
		failure  misskeytest.FakeFailure
		post     func(p *planned, post *service.Post)
		state    service.ScheduledState
		problem  service.ScheduleProblem
		posted   int
	}{
		"no answer, posted": {endpoint: create, failure: misskeytest.FakeFailure{Status: 500, Code: "INTERNAL_ERROR", After: true},
			state: service.ScheduledUnknown, problem: "no_answer", posted: 1},
		"no answer": {endpoint: create, failure: misskeytest.FakeFailure{Status: http.StatusBadGateway},
			state: service.ScheduledUnknown, problem: "no_answer"},
		"limit": {endpoint: create, failure: misskeytest.FakeFailure{Status: 429, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 600},
			state: service.ScheduledPending, problem: "rate_limited"},
		"long limit": {endpoint: create, failure: misskeytest.FakeFailure{Status: 429, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 7200},
			state: service.ScheduledFailed, problem: "rate_limited"},
		"words": {endpoint: create, failure: misskeytest.FakeFailure{Status: 400, Code: "CONTAINS_PROHIBITED_WORDS"},
			state: service.ScheduledFailed, problem: "prohibited_words"},
		"moved": {endpoint: create, failure: misskeytest.FakeFailure{Status: 403, Code: "YOUR_ACCOUNT_MOVED"},
			state: service.ScheduledFailed, problem: "account_gone"},
		"something new": {endpoint: create, failure: misskeytest.FakeFailure{Status: 400, Code: "SOMETHING_NEW"},
			state: service.ScheduledFailed, problem: "refused"},
		"down before it was sent": {endpoint: "notes/show", failure: misskeytest.FakeFailure{Status: http.StatusBadGateway},
			post: replying, state: service.ScheduledPending, problem: "server_unavailable"},
		"original gone": {endpoint: "notes/show", failure: misskeytest.FakeFailure{Status: 400, Code: "NO_SUCH_NOTE"},
			post: replying, state: service.ScheduledFailed, problem: "note_gone"},
		"file gone": {post: func(_ *planned, post *service.Post) { post.FileIDs = []string{"f1"} },
			state: service.ScheduledFailed, problem: "file_gone"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPlanned(t)
			post := public("x")
			if test.post != nil {
				test.post(p, &post)
			}
			content := contentOf(post)
			for _, id := range post.FileIDs {
				content.Files = append(content.Files, service.ScheduledFile{ID: id, Name: "a"})
			}
			made, err := p.Schedule(t.Context(), p.actor, p.c.ID, service.NewSubmissionKey(), inAnHour(), content)
			must(t, err)
			p.moveTo(made, time.Second)
			if test.endpoint != "" {
				p.server.Fail(test.endpoint, test.failure)
			}
			p.settled()
			got := p.want(name, made, test.state, test.problem)
			if n := len(p.server.Posts()); n != test.posted {
				t.Errorf("%d notes, want %d", n, test.posted)
			}
			if got.Problem.Explain() == "" {
				t.Errorf("nobody explains %s", got.Problem)
			}
			if wait := time.Until(got.NextTry); name == "limit" && (wait < 9*time.Minute || wait > 10*time.Minute) {
				t.Errorf("the next try is in %v", wait)
			}
			// Nothing else is tried by itself, but for those that wait.
			p.server.Fail(test.endpoint, misskeytest.FakeFailure{})
			p.exec("UPDATE scheduled_posts SET next_try_at = now() WHERE id = $1", made.ID)
			p.settled()
			want := test.state
			if want == service.ScheduledPending {
				want, test.posted = service.ScheduledPosted, 1
			}
			if got := p.now(made); got.State != want || len(p.server.Posts()) != test.posted {
				t.Errorf("afterwards it is %s with %d notes", got.State, len(p.server.Posts()))
			}
		})
	}
}

func replying(p *planned, post *service.Post) {
	post.ReplyID = p.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x"})[0]
}

// Misskey counts for the whole account, and refused calls as well.
func TestLimitHoldsTheWholeAccount(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	var made []service.ScheduledPost
	for i := range 5 {
		made = append(made, p.due(p.c, fmt.Sprint(i), time.Second))
	}
	p.server.Fail("notes/create", misskeytest.FakeFailure{Status: 429, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 600})
	p.server.Calls()
	p.settled()
	if n := count(p.server.Calls(), "notes/create"); n != 1 {
		t.Errorf("the server was asked %d times", n)
	}
	for _, post := range made {
		p.want("held", post, service.ScheduledPending, "rate_limited")
	}
}

func count(list []string, wanted string) (n int) {
	for _, one := range list {
		if one == wanted {
			n++
		}
	}
	return n
}

func TestRefusedKeyHoldsPosts(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	first, second := p.due(p.c, "first", time.Minute), p.due(p.c, "second", time.Second)
	p.server.Revoke(p.key)
	p.settled()
	p.wantState(p.c.ID, "invalid")
	p.want("without a key", first, service.ScheduledPending, service.ProblemUnusable)
	p.want("without a key", second, service.ScheduledPending, "")

	// It takes too long until somebody notices.
	p.moveTo(first, 2*time.Hour)
	p.settled()
	p.want("too late", first, service.ScheduledFailed, service.ProblemUnusable)
	_, err := p.ReplaceKey(t.Context(), p.actor, p.c.ID, config.NewSecret(p.server.AddKey("ali")))
	must(t, err)
	p.settled()
	p.want("too late", first, service.ScheduledFailed, service.ProblemUnusable)
	p.want("with a new key", second, service.ScheduledPosted, "")
	wantPosts(t, "with a new key", p.server, "ali: second")
}

// mikao or the account was away for long. Nothing gets lost, and nothing
// goes out long after its time.
func TestLatePosts(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	recent, old := p.due(p.c, "recent", 55*time.Minute), p.due(p.c, "old", 61*time.Minute)
	bob := p.add("bob", authz.User)
	ofBob, _ := p.connect(bob, p.server, "bo")
	disabled := &planned{p.connected, bob, service.AsUser(bob.ID), ofBob, ""}
	held := disabled.due(ofBob, "held", time.Second)
	_, err := p.DisableUser(t.Context(), commandLine, bob.ID)
	must(t, err)
	p.settled()
	p.want("recent", recent, service.ScheduledPosted, "")
	p.want("old", old, service.ScheduledFailed, service.ProblemMissed)
	wantPosts(t, "late", p.server, "ali: recent")

	p.moveTo(held, 3*24*time.Hour)
	p.settled()
	_, err = p.EnableUser(t.Context(), commandLine, bob.ID)
	must(t, err)
	p.settled()
	disabled.want("held", held, service.ScheduledFailed, service.ProblemUnusable)
	wantPosts(t, "enabled again", p.server, "ali: recent")

	_, err = p.RetryScheduled(t.Context(), p.actor, p.c.ID, old.ID, 0)
	must(t, err)
	p.settled()
	p.want("sent all the same", old, service.ScheduledPosted, "")
}

// What a scheduler was sending when it ended is not sent again.
func TestAbandonedPostIsUnknown(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	made, current := p.due(p.c, "cut off", time.Minute), p.due(p.c, "just now", time.Minute)
	p.exec("UPDATE scheduled_posts SET state = 'sending', claim = gen_random_uuid(), claimed_at = now() - interval '3 minutes' WHERE id = $1", made.ID)
	p.exec("UPDATE scheduled_posts SET state = 'sending', claim = gen_random_uuid(), claimed_at = now() - interval '1 minute' WHERE id = $1", current.ID)
	p.settled()
	p.want("abandoned", made, service.ScheduledUnknown, service.ProblemInterrupted)
	p.want("may still be sent", current, service.ScheduledSending, "")
	wantPosts(t, "abandoned", p.server)

	_, err := p.ResolveScheduled(t.Context(), p.actor, p.c.ID, made.ID, 0, false)
	must(t, err)
	p.settled()
	wantPosts(t, "sent again", p.server, "ali: cut off")
}

// A sender that wakes up after its post was given up still tells what it
// knows, but not against the owner's decision.
func TestSlowSender(t *testing.T) {
	t.Parallel()
	for _, decided := range []bool{false, true} {
		t.Run(fmt.Sprint(decided), func(t *testing.T) {
			t.Parallel()
			p := newPlanned(t)
			made := p.due(p.c, "slow", time.Second)
			inside, release := make(chan struct{}), make(chan struct{})
			p.server.Before("notes/create", func() { close(inside); <-release })
			stop := p.run()
			<-inside
			p.exec("UPDATE scheduled_posts SET claimed_at = now() - interval '3 minutes' WHERE id = $1", made.ID)
			runScheduler(t, p.another())
			p.until("it is given up", func() bool {
				var state string
				p.scan(&state, "SELECT state FROM scheduled_posts WHERE id = $1", made.ID)
				return state == "unknown"
			})
			want := service.ScheduledPosted
			if decided {
				p.exec("UPDATE scheduled_posts SET due_at = now() + interval '1 hour' WHERE id = $1", made.ID)
				_, err := p.ResolveScheduled(t.Context(), p.actor, p.c.ID, made.ID, 0, false)
				must(t, err)
				want = service.ScheduledPending
			}
			close(release)
			stop()
			p.want("in the end", made, want, "")
			wantPosts(t, "slow", p.server, "ali: slow")
		})
	}
}

// One that takes too long to prepare a post loses it, and does not send it.
func TestSlowPreparation(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	post := public("once")
	replying(p, &post)
	made := p.schedule(p.c, inAnHour(), post)
	p.moveTo(made, time.Second)
	inside, release := make(chan struct{}), make(chan struct{})
	p.server.Before("notes/show", func() { close(inside); <-release })
	stop := p.run()
	<-inside
	p.exec("UPDATE scheduled_posts SET claimed_at = now() - interval '3 minutes' WHERE id = $1", made.ID)
	runScheduler(t, p.another())
	p.wait("it", made, service.ScheduledPosted)
	close(release)
	stop()
	p.want("in the end", made, service.ScheduledPosted, "")
	wantPosts(t, "prepared twice", p.server, "ali: once")
}

// A scheduler that is told to stop leaves what it has not begun to send,
// and finishes the rest.
func TestSchedulerStops(t *testing.T) {
	t.Parallel()
	for endpoint, want := range map[string]service.ScheduledState{
		"notes/show": service.ScheduledPending, "notes/create": service.ScheduledPosted,
	} {
		t.Run(endpoint, func(t *testing.T) {
			t.Parallel()
			p := newPlanned(t)
			post := public("x")
			replying(p, &post)
			made := p.schedule(p.c, inAnHour(), post)
			p.moveTo(made, time.Second)
			inside, release := make(chan struct{}), make(chan struct{})
			p.server.Before(endpoint, func() { close(inside); <-release })
			stop := p.run()
			<-inside
			time.AfterFunc(50*time.Millisecond, func() { close(release) })
			stop()
			p.want("stopped", made, want, "")
			// The next one need not wait until the claim is too old.
			p.run()
			p.wait("it", made, service.ScheduledPosted)
			wantPosts(t, "in the end", p.server, "ali: x")
		})
	}
}

// Servers that do not answer hold up neither others nor all that one
// process can send.
func TestSlowServersDoNotDelayOthers(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	slow := &slowServers{release: make(chan struct{})}
	const answer = `{"createdNote": {"id": "n1"}}`
	servers := []*misskeytest.Fake{p.server, p.other}
	for range 4 {
		servers = append(servers, slow.newSlowServer(t, "notes/create", 1, answer))
	}
	p.guard = misskeytest.Guard(t, servers...)
	p.restart(p.guard, p.keyFile)

	// Many users of one server, and one user of many.
	for i := range 6 {
		user := p.add(fmt.Sprintf("user%d", i), authz.User)
		c, _ := p.connect(user, servers[2], fmt.Sprintf("u%d", i))
		(&planned{p.connected, user, service.AsUser(user.ID), c, ""}).due(c, "x", time.Minute)
	}
	bob := p.add("bob", authz.User)
	for i := range 6 {
		c, _ := p.connect(bob, servers[3+i%3], fmt.Sprintf("b%d", i))
		(&planned{p.connected, bob, service.AsUser(bob.ID), c, ""}).due(c, "x", time.Minute)
	}
	stop := p.run()
	p.until("the slow servers are busy", func() bool { running, _ := slow.calls(); return running == 8 })
	for i := range 3 {
		p.wait("a post to another server", p.due(p.c, fmt.Sprint(i), 0), service.ScheduledPosted)
	}
	if running, most := slow.calls(); running != 8 || most != 8 {
		t.Errorf("%d calls are running, and %d were", running, most)
	}
	close(slow.release)
	p.until("the slow ones are posted", func() bool {
		var left int
		p.scan(&left, "SELECT count(*) FROM scheduled_posts WHERE state <> 'posted'")
		return left == 0
	})
	stop()
}
