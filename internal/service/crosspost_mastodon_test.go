package service_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"mikao/internal/service"
)

// mixed is a reading whose user has a Misskey account too.
type mixed struct {
	*reading
	misskey service.Connection
	planned *planned
}

func newMixed(t *testing.T) *mixed {
	t.Helper()
	f := newReading(t)
	owner := f.get(f.c.OwnerID)
	c, key := f.connect(owner, f.server, "bo")
	return &mixed{f, c, &planned{f.connected, owner, f.owner, c, key}}
}

// file uploads a file with an account.
func (m *mixed) file(c service.Connection, sensitive bool) service.ScheduledFile {
	m.t.Helper()
	file, err := m.UploadFile(m.t.Context(), m.owner, c.ID, service.NewFile{Name: "a.png", Size: 3, Content: strings.NewReader("abc"), Sensitive: sensitive && !c.Abilities().SensitiveNotes})
	must(m.t, err)
	stored := service.ScheduledFileOf(file)
	stored.Sensitive = sensitive
	return stored
}

func (m *mixed) cross(post service.Post) service.CrossPost { return cross(post, m.misskey, m.c) }

func (m *mixed) crossPost(p service.CrossPost) []service.CrossResult {
	m.t.Helper()
	results, err := m.CrossPost(m.t.Context(), m.owner, p)
	must(m.t, err)
	return results
}

func TestCrossPostToBothKinds(t *testing.T) {
	t.Parallel()
	m := newMixed(t)
	m.mastodon.SetPreferences("private", false, "de")
	post := public("hello")
	post.Visibility = "home"
	p := m.cross(post)
	p.Targets[0].Files = []service.ScheduledFile{m.file(m.misskey, true)}
	p.Targets[1].Files = []service.ScheduledFile{m.file(m.c, true)}
	for range 2 {
		wantOutcomes(t, "both", m.crossPost(p), posted, posted)
	}
	wantPosts(t, "both", m.server, "bo: hello")
	m.wantPosted("both", 1)
	// Each server gets what it knows: the mark of the note, not that of a file,
	// and what the account has set does not decide who sees it.
	got := m.last().Params
	if got["sensitive"] != true && got["sensitive"] != "true" || got["visibility"] != "unlisted" || got["language"] != "de" {
		t.Errorf("got %+v", got)
	}
	if files := m.server.Files(); len(files) != 1 || !files[0].Sensitive {
		t.Errorf("got %+v", files)
	}

	// A note that is sensitive as a whole must not show a file elsewhere.
	p = m.cross(post)
	p.Post.Sensitive = true
	p.Targets[0].Files = []service.ScheduledFile{m.file(m.misskey, false)}
	p.Targets[1].Files = []service.ScheduledFile{m.file(m.c, false)}
	results := m.crossPost(p)
	wantOutcomes(t, "not marked", results, refused, notSent)
	wantInputError(t, "not marked", results[0].Err, "files", "are to be sensitive")
	m.wantPosted("not marked", 1)

	// The server gives no clear answer.
	m.mastodon.FailAfter("/api/v1/statuses", http.StatusInternalServerError)
	p = m.cross(public("lost"))
	wantOutcomes(t, "lost", m.crossPost(p), posted, unknown)
	m.mastodon.FailAfter("/api/v1/statuses", 0)
	wantOutcomes(t, "lost, again", m.crossPost(p), posted, unknown)
	m.wantPosted("lost", 2)
}

func TestCrossPostChecksForMastodon(t *testing.T) {
	t.Parallel()
	m := newMixed(t)
	m.mastodon.SetEmojis("blob")
	check := func(p service.CrossPost, at *time.Time) []service.CrossResult {
		t.Helper()
		return must1(m.CheckCrossPost(t.Context(), m.owner, p, at))
	}
	poll := public("vote")
	poll.Poll = &service.PostPoll{Choices: []string{"a", "b"}}
	results := check(m.cross(poll), nil)
	wantOutcomes(t, "a poll without an end", results, notSent, refused)
	wantInputError(t, "a poll without an end", results[1].Err, "poll", "must have an end")
	wantOutcomes(t, "too long", check(m.cross(public(strings.Repeat("x", 501))), nil), notSent, refused)

	for text, warned := range map[string]bool{
		"**bold**": true, "$[tada x]": true, "[a](https://x.example)": true, "<small>x</small>": true, "```\nx\n```": true,
		"2 * 3 ** 4": false, "$5 [a]": false, "a < b > c": false, "plain": false,
	} {
		results := check(m.cross(public(text)), nil)
		wantOutcomes(t, text, results, notSent, notSent)
		if len(results[0].Warnings) != 0 || (len(results[1].Warnings) == 1) != warned {
			t.Errorf("%q: got %q and %q", text, results[0].Warnings, results[1].Warnings)
		}
	}
	if got := check(m.cross(public(":blob: :nope:")), nil)[1].Warnings; len(got) != 1 || !strings.Contains(got[0].Text, ":nope:,") {
		t.Errorf("got %q", got)
	}

	// Files that are not uploaded yet would be deleted before that time.
	p := m.cross(public("later"))
	for i := range p.Targets {
		p.Targets[i].Files = []service.ScheduledFile{{ID: "0"}}
	}
	tomorrow, soon := time.Now().Add(30*time.Hour), inAnHour()
	results = check(p, &tomorrow)
	wantOutcomes(t, "tomorrow", results, notSent, refused)
	var expire *service.FilesExpireError
	if !errors.As(results[1].Err, &expire) {
		t.Errorf("got %v", results[1].Err)
	}
	wantOutcomes(t, "soon", check(p, &soon), notSent, notSent)
	m.mastodon.Calls()
	check(m.cross(public("typing")), nil)
	if calls := m.mastodon.Calls(); len(calls) != 0 {
		t.Errorf("a check while somebody types asks for %q", calls)
	}
}

func TestCrossScheduleOnBothKinds(t *testing.T) {
	t.Parallel()
	m := newMixed(t)
	m.mastodon.SetPreferences("public", false, "id")
	p := m.cross(public("later"))
	p.Targets[0].Files = []service.ScheduledFile{m.file(m.misskey, false)}
	p.Targets[1].Files = []service.ScheduledFile{m.file(m.c, false)}
	schedule := func(at time.Time) []service.CrossResult {
		t.Helper()
		return must1(m.CrossSchedule(t.Context(), m.owner, at, p))
	}
	// The file of one account limits the time of all, and nothing is scheduled.
	results := schedule(time.Now().Add(30 * time.Hour))
	wantOutcomes(t, "too late for one", results, notSent, refused)
	var expire *service.FilesExpireError
	if !errors.As(results[1].Err, &expire) {
		t.Errorf("got %v", results[1].Err)
	}
	at := inAnHour()
	results = schedule(at)
	wantOutcomes(t, "in time", results, planed, planed)
	first := []service.ScheduledPost{*results[0].Scheduled, *results[1].Scheduled}
	if got := first[1].Content.Post.Language; got != "id" {
		t.Errorf("the language is %q", got)
	}
	// Also after the language was filled in.
	results = schedule(at)
	wantOutcomes(t, "again", results, planed, planed)
	if results[1].Scheduled.ID != first[1].ID {
		t.Error("it was scheduled twice")
	}

	var named []service.CrossScheduledPost
	for _, one := range first {
		named = append(named, service.CrossScheduledPost{ConnectionID: one.ConnectionID, ID: one.ID, Version: one.Version})
	}
	results = must1(m.EditCrossScheduled(t.Context(), m.owner, time.Now().Add(30*time.Hour), public("changed"), named))
	wantOutcomes(t, "moved too far", results, notSent, refused)
	results = must1(m.EditCrossScheduled(t.Context(), m.owner, at, public("changed"), named))
	wantOutcomes(t, "changed", results, planed, planed)
	for _, one := range first {
		m.planned.moveTo(one, time.Second)
	}
	m.planned.run()
	for _, one := range first {
		m.planned.wait("a post", one, service.ScheduledPosted)
	}
	wantPosts(t, "in the end", m.server, "bo: changed")
	if got := m.last().Params; got["status"] != "changed" {
		t.Errorf("got %+v", got)
	}
	m.wantPosted("in the end", 1)
}
