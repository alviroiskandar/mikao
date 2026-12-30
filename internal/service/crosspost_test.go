package service_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// crossing is a planned with three accounts of one user on two servers.
type crossing struct {
	*planned
	same, far service.Connection // on the server of c, and on the other one
}

func newCrossing(t *testing.T) *crossing {
	t.Helper()
	p := newPlanned(t)
	same, _ := p.connect(p.owner, p.server, "bo")
	far, _ := p.connect(p.owner, p.other, "cat")
	return &crossing{p, same, far}
}

// cross is a cross post of accounts with new keys.
func cross(post service.Post, accounts ...service.Connection) service.CrossPost {
	p := service.CrossPost{Post: post}
	for _, c := range accounts {
		p.Targets = append(p.Targets, service.CrossTarget{ConnectionID: c.ID, Key: service.NewSubmissionKey()})
	}
	return p
}

func (c *crossing) all(text string) service.CrossPost { return cross(public(text), c.c, c.same, c.far) }

func (c *crossing) post(p service.CrossPost) []service.CrossResult {
	c.t.Helper()
	results, err := c.CrossPost(c.t.Context(), c.actor, p)
	must(c.t, err)
	return results
}

func wantOutcomes(t *testing.T, what string, results []service.CrossResult, want ...service.CrossOutcome) {
	t.Helper()
	got := []service.CrossOutcome{}
	for _, r := range results {
		got = append(got, r.Outcome)
	}
	if !slices.Equal(got, want) {
		var errs []error
		for _, r := range results {
			errs = append(errs, r.Err)
		}
		t.Errorf("%s: got %v (%v), want %v", what, got, errs, want)
	}
}

const (
	posted    = service.CrossPosted
	planed    = service.CrossScheduled
	sending   = service.CrossSending
	unknown   = service.CrossUnknown
	refused   = service.CrossRefused
	notSent   = service.CrossNotSent
	ownWords  = "for cats"
	bothTimes = "hello"
)

func TestCrossPost(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	own := ownWords
	p.Targets[2].Text = &own
	file, err := c.UploadFile(t.Context(), c.actor, c.far.ID, service.NewFile{Name: "cat.png", Size: 3, Content: strings.NewReader("cat")})
	must(t, err)
	p.Targets[2].Files = []service.ScheduledFile{service.ScheduledFileOf(file)}
	for _, what := range []string{"first", "again"} {
		results := c.post(p)
		wantOutcomes(t, what, results, posted, posted, posted)
		for i, connection := range []service.Connection{c.c, c.same, c.far} {
			if r := results[i]; r.Connection.ID != connection.ID || r.Posted.ID == "" || r.Posted.Note == nil {
				t.Errorf("%s: got %+v", what, r)
			}
		}
		// Those on one server are posted in the order of the targets.
		wantPosts(t, what, c.server, "ali: hello", "bo: hello")
		wantPosts(t, what, c.other, "cat: for cats")
	}
	if files := c.other.Posts()[0].FileIDs; !slices.Equal(files, []string{file.ID}) {
		t.Errorf("the files are %q", files)
	}

	// Another text with the same keys posts nothing.
	p.Post.Text = "something else"
	p.Targets[2].Text = nil
	wantOutcomes(t, "other text", c.post(p), unknown, unknown, unknown)
	wantPosts(t, "other text", c.server, "ali: hello", "bo: hello")
}

// A draft was sent for one account, the answer got lost, and its author adds
// others before trying again.
func TestCrossPostAfterPostingAlone(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	alone := public(bothTimes)
	alone.RecipientIDs, alone.FileIDs = []string{}, []string{} // as the page sends them
	first, err := c.Post(t.Context(), c.actor, c.c.ID, p.Targets[0].Key, alone)
	must(t, err)
	results := c.post(p)
	wantOutcomes(t, "with others", results, posted, posted, posted)
	if results[0].Posted.ID != first.ID {
		t.Errorf("got the note %s, want %s", results[0].Posted.ID, first.ID)
	}
	wantPosts(t, "with others", c.server, "ali: hello", "bo: hello")
}

func TestCrossPostChecksAllBeforeTheFirst(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	c.other.SetLimits(5, 1<<20)
	results := c.post(c.all("too long"))
	wantOutcomes(t, "too long for one", results, notSent, notSent, refused)
	wantInputError(t, "too long for one", results[2].Err, "text", "the server allows 5")

	short := "fits"
	p := c.all("too long")
	p.Targets[2].Text = &short
	wantOutcomes(t, "with a text of its own", c.post(p), posted, posted, posted)

	_, err := c.DisableConnection(t.Context(), c.actor, c.same.ID)
	must(t, err)
	results = c.post(c.all("x"))
	wantOutcomes(t, "one is disabled", results, notSent, refused, notSent)
	wantError(t, "one is disabled", results[1].Err, service.ErrDisabled)

	// One that has posted before does not look as if it had not.
	wantOutcomes(t, "disabled since", c.post(p), posted, posted, posted)
	wantPosts(t, "at the end", c.server, "ali: too long", "bo: too long")
	wantPosts(t, "at the end", c.other, "cat: fits")
}

func TestCrossPostRefusesInput(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	for what, test := range map[string]struct {
		change      func(*service.CrossPost)
		field, says string
	}{
		"none":      {func(p *service.CrossPost) { p.Targets = nil }, "accounts", "are missing"},
		"twice":     {func(p *service.CrossPost) { p.Targets[1] = p.Targets[0] }, "accounts", "twice"},
		"many":      {func(p *service.CrossPost) { p.Targets = make([]service.CrossTarget, 11) }, "accounts", "more than 10"},
		"reply":     {func(p *service.CrossPost) { p.Post.ReplyID = "a1" }, "note", "reply"},
		"quote":     {func(p *service.CrossPost) { p.Post.QuoteID = "a1" }, "note", "quote"},
		"direct":    {func(p *service.CrossPost) { p.Post.Visibility = misskey.VisibilitySpecified }, "visibility", "direct"},
		"recipient": {func(p *service.CrossPost) { p.Post.RecipientIDs = []string{"u1"} }, "visibility", "direct"},
		"local":     {func(p *service.CrossPost) { p.Post.LocalOnly = true }, "note", "stay"},
		"files":     {func(p *service.CrossPost) { p.Post.FileIDs = []string{"f1"} }, "files", "each account"},
		"key":       {func(p *service.CrossPost) { p.Targets[1].Key = "short" }, "key", "20 to 64"},
	} {
		p := c.all(bothTimes)
		test.change(&p)
		_, err := c.CrossPost(t.Context(), c.actor, p)
		wantInputError(t, what, err, test.field, test.says)
		_, err = c.CrossSchedule(t.Context(), c.actor, inAnHour(), p)
		wantInputError(t, what+", later", err, test.field, test.says)
	}
	for what, change := range map[string]func(*service.CrossPost){
		"no text":    func(p *service.CrossPost) { p.Post.Text = " " },
		"visibility": func(p *service.CrossPost) { p.Post.Visibility = "all" },
	} {
		p := c.all(bothTimes)
		change(&p)
		wantOutcomes(t, what, c.post(p), refused, refused, refused)
	}
	wantPosts(t, "refused", c.server)
	wantPosts(t, "refused", c.other)
}

// All of the accounts have to be the actor's own, or nothing happens.
func TestCrossPostNeedsOnesOwnAccounts(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	eve := c.add("eve", authz.Superadmin)
	theirs, _ := c.connect(eve, c.other, "eve")
	gone := theirs
	gone.ID = uuid.NewV7()
	operations := map[string]func(p service.CrossPost) error{
		"post": func(p service.CrossPost) error {
			_, err := c.CrossPost(t.Context(), c.actor, p)
			return err
		},
		"schedule": func(p service.CrossPost) error {
			_, err := c.CrossSchedule(t.Context(), c.actor, inAnHour(), p)
			return err
		},
		"check": func(p service.CrossPost) error {
			_, err := c.CheckCrossPost(t.Context(), c.actor, p, nil)
			return err
		},
		"look up": func(p service.CrossPost) error {
			_, err := c.LookUpCrossPost(t.Context(), c.actor, []service.CrossKey{{ConnectionID: p.Targets[1].ConnectionID, Key: p.Targets[1].Key}})
			return err
		},
		"save": func(p service.CrossPost) error {
			_, err := c.CreateAccountSet(t.Context(), c.actor, "x", []uuid.UUID{p.Targets[0].ConnectionID, p.Targets[1].ConnectionID})
			return err
		},
	}
	for what, run := range operations {
		other, missing := run(cross(public("x"), c.c, theirs)), run(cross(public("x"), c.c, gone))
		wantError(t, what+" with somebody else's", other, service.ErrAccountNotFound)
		if missing == nil || other == nil || missing.Error() != other.Error() {
			t.Errorf("%s: %v for one that is gone, but %v for somebody else's", what, missing, other)
		}
	}
	// A superadmin manages the accounts of others, but posts with none.
	_, err := c.CrossPost(t.Context(), service.AsUser(eve.ID), cross(public("x"), theirs, c.c))
	wantError(t, "a superadmin", err, service.ErrAccountNotFound)
	_, err = c.CrossPost(t.Context(), commandLine, cross(public("x"), c.c, theirs))
	wantInputError(t, "accounts of two", err, "accounts", "several users")
	wantPosts(t, "of others", c.server)
	wantPosts(t, "of others", c.other)

	wantOutcomes(t, "the command line", must1(c.CrossPost(t.Context(), commandLine, c.all("x"))), posted, posted, posted)
	var recorded int
	c.scan(&recorded, "SELECT count(*) FROM audit_log WHERE action = 'connection.post'")
	if recorded != 3 {
		t.Errorf("%d uses were recorded, want 3", recorded)
	}
}

func must1[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// What went well stays, what was refused can be tried again, and what is
// unknown is never repeated.
func TestCrossPostPartly(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	third, _ := c.connect(c.owner, c.other, "dog")
	for _, test := range []struct {
		name    string
		failure misskeytest.FakeFailure
		outcome service.CrossOutcome
		again   service.CrossOutcome
		posts   int
	}{
		{"refused", misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "CONTAINS_PROHIBITED_WORDS"}, refused, posted, 2},
		{"limited", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 60}, refused, posted, 2},
		{"unknown, and not made", misskeytest.FakeFailure{Status: http.StatusBadGateway}, unknown, unknown, 0},
		{"unknown, but made", misskeytest.FakeFailure{Status: http.StatusBadGateway, After: true}, unknown, unknown, 2},
	} {
		before, far := len(c.server.Posts()), len(c.other.Posts())
		p := cross(public(test.name), c.c, c.far, third)
		c.other.Fail("notes/create", test.failure)
		wantOutcomes(t, test.name, c.post(p), posted, test.outcome, test.outcome)
		c.other.Fail("notes/create", misskeytest.FakeFailure{})
		wantOutcomes(t, test.name+", again", c.post(p), posted, test.again, test.again)
		if n := len(c.server.Posts()) - before; n != 1 {
			t.Errorf("%s: posted %d times on the server that works", test.name, n)
		}
		if n := len(c.other.Posts()) - far; n != test.posts {
			t.Errorf("%s: %d notes, want %d", test.name, n, test.posts)
		}
	}
}

func TestCrossPostAtTheSameTime(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	another := c.another()
	var asking sync.WaitGroup
	for i := range 8 {
		asking.Go(func() {
			s := c.Service
			if i%2 == 1 {
				s = another
			}
			results, err := s.CrossPost(t.Context(), c.actor, p)
			if err != nil {
				t.Error(err)
			}
			for _, r := range results {
				if r.Outcome != posted && r.Outcome != sending {
					t.Errorf("got %s, %v", r.Outcome, r.Err)
				}
			}
		})
	}
	asking.Wait()
	wantOutcomes(t, "afterwards", c.post(p), posted, posted, posted)
	wantPosts(t, "at once", c.other, "cat: hello")
	if got := texts(c.server); len(got) != 2 {
		t.Errorf("posted were %q", got)
	}
}

// Nobody waits longer than they want for a slow server, and it goes on.
func TestCrossPostToASlowServer(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	inside, release := make(chan struct{}), make(chan struct{})
	c.other.Before("notes/create", func() { close(inside); <-release })
	ctx, leave := context.WithCancel(t.Context())
	got := make(chan []service.CrossResult, 1)
	go func() {
		results, err := c.CrossPost(ctx, c.actor, p)
		if err != nil {
			t.Error(err)
		}
		got <- results
	}()
	<-inside
	c.until("the others are posted", func() bool { return len(c.server.Posts()) == 2 })
	leave()
	if results := <-got; results[2].Outcome != sending {
		t.Errorf("got %+v", results[2])
	}
	keys := []service.CrossKey{}
	for _, target := range p.Targets {
		keys = append(keys, service.CrossKey{ConnectionID: target.ConnectionID, Key: target.Key})
	}
	lookUp := func() []service.CrossResult { return must1(c.LookUpCrossPost(t.Context(), c.actor, keys)) }
	c.until("the others are written down", func() bool { return service.AllCross(lookUp()[:2], posted) })
	wantOutcomes(t, "looked up", lookUp(), posted, posted, sending)
	wantOutcomes(t, "asked again", c.post(p), posted, posted, sending)
	close(release)
	c.until("it is posted", func() bool { return lookUp()[2].Outcome == posted })
	wantPosts(t, "in the end", c.other, "cat: hello")
}

// The process was killed while it asked one server, and before another.
func TestCrossPostAfterAKill(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	c.post(service.CrossPost{Post: p.Post, Targets: p.Targets[:2]})
	c.exec("UPDATE submissions SET note_id = '', created_at = now() - interval '3 minutes' WHERE connection_id = $1", c.same.ID)
	wantOutcomes(t, "afterwards", c.post(p), posted, unknown, posted)
	wantPosts(t, "afterwards", c.server, "ali: hello", "bo: hello")
	wantPosts(t, "afterwards", c.other, "cat: hello")

	// Its author has looked, and says that it was not posted.
	p.Targets[1].Key = service.NewSubmissionKey()
	wantOutcomes(t, "with a new key", c.post(p), posted, posted, posted)
	wantPosts(t, "with a new key", c.server, "ali: hello", "bo: hello", "bo: hello")
}

func TestNamesWithoutServer(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	check := func(p service.CrossPost) []service.CrossResult {
		t.Helper()
		return must1(c.CheckCrossPost(t.Context(), c.actor, p, nil))
	}
	for _, text := range []string{"hi @bob", "@bob: hi", "(@bob)", "日本@bob", "@bob@ hi", "@a.b", "@bob@x.example @eve", "/@bob"} {
		wantOutcomes(t, text, check(c.all(text)), refused, refused, refused)
		wantOutcomes(t, text+" on one server", check(cross(public(text), c.c, c.same)), notSent, notSent)
	}
	for _, text := range []string{"@bob@x.example", "mail a@b.example", "https://x.example/@bob", "a @ b", "@bob@日本.example"} {
		wantOutcomes(t, text, check(c.all(text)), notSent, notSent, notSent)
	}
	p := c.all("hi @bob")
	own := "hi @cathy"
	p.Targets[2].Text = &own
	wantOutcomes(t, "the others are on one server", check(p), notSent, notSent, notSent)
	for i := range p.Targets {
		p.Targets[i].Text = &own
	}
	wantOutcomes(t, "texts of their own", check(p), notSent, notSent, notSent)
	p.Post.CW = "about @bob"
	results := check(p)
	wantOutcomes(t, "the warning is for all", results, refused, refused, refused)
	wantInputError(t, "the warning is for all", results[0].Err, "note", "@bob@"+c.server.Host)
	p.Post.CW, p.Post.Poll = "", &service.PostPoll{Choices: []string{"@bob", "b"}}
	wantOutcomes(t, "a poll", check(p), refused, refused, refused)
	if n := len(c.server.Posts()) + len(c.other.Posts()); n != 0 {
		t.Errorf("checking has posted %d notes", n)
	}
}

func TestCrossPostWarnings(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	c.server.SetEmojis(map[string]string{"blobcat": "https://x.example/a.png"})
	c.other.SetEmojis(map[string]string{"neko": "https://x.example/b.png"})
	for text, want := range map[string][2]string{
		":blobcat: at 12:30:45": {"", ":blobcat:"},
		"none":                  {"", ""},
		":a: :neko:":            {":a:, :neko:", ":a:"},
		"https://x.example/:a:": {"", ""},
		"x:a:":                  {"", ""},
	} {
		results := must1(c.CheckCrossPost(t.Context(), c.actor, cross(public(text), c.c, c.far), nil))
		wantOutcomes(t, text, results, notSent, notSent)
		for i, names := range want {
			got, sign := "", ""
			for _, warning := range results[i].Warnings {
				got, sign = got+warning.Text, sign+warning.Sign
			}
			if n := strings.Count(names, ",") + 1; names != "" && sign != fmt.Sprintf("%d emoji missing", n) {
				t.Errorf("%q on server %d: the sign is %q", text, i, sign)
			}
			if names == "" && got != "" || !strings.Contains(got, names+",") && names != "" {
				t.Errorf("%q on server %d: got %q, want %q", text, i, got, names)
			}
		}
	}
	p := cross(public(":neko:"), c.c, c.far)
	wantOutcomes(t, "it is no refusal", c.post(p), posted, posted)
}
