package service_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// id returns the id of a user of the server.
func (f *reading) id(name string) string {
	f.t.Helper()
	user, err := f.FindRecipient(f.t.Context(), f.owner, f.c.ID, "@"+name)
	must(f.t, err)
	return user.ID
}

func (f *reading) post(p service.Post) (api.Posted, error) {
	posted, err := f.Post(f.t.Context(), f.owner, f.c.ID, service.NewSubmissionKey(), p)
	return api.NewPosted(f.c, posted), err
}

func (f *reading) mustPost(p service.Post) api.Posted {
	f.t.Helper()
	posted, err := f.post(p)
	must(f.t, err)
	return posted
}

// last returns what the server was asked to post last.
func (f *reading) last() mastodontest.FakePost {
	f.t.Helper()
	all := f.mastodon.Posted()
	if len(all) == 0 {
		f.t.Fatal("nothing was posted")
	}
	return all[len(all)-1]
}

func (f *reading) wantPosted(what string, want int) {
	f.t.Helper()
	if n := len(f.mastodon.Posted()); n != want {
		f.t.Errorf("%s: %d posts were made, want %d", what, n, want)
	}
}

func (f *reading) upload(name string) misskey.DriveFile {
	f.t.Helper()
	file, err := f.UploadFile(f.t.Context(), f.owner, f.c.ID, service.NewFile{Name: name, Size: 3, Content: strings.NewReader("abc")})
	must(f.t, err)
	return file
}

func TestMastodonPostSendsEverything(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "bob"}, user{Acct: "eve@far.example"})
	f.mastodon.SetPreferences("private", true, "id")
	file := f.upload("Tulips.png")
	posted := f.mustPost(service.Post{
		Text: "hello", CW: "careful", Visibility: misskey.VisibilityHome, FileIDs: []string{file.ID}, Sensitive: true, Language: "de",
		Poll: &service.PostPoll{Choices: []string{"a", "b"}, Multiple: true, OpenFor: 300},
	})
	got := f.last()
	want := `{"language":"de","media_ids":["` + file.ID + `"],"poll":{"expires_in":300,"multiple":true,"options":["a","b"]},` +
		`"sensitive":true,"spoiler_text":"careful","status":"hello","visibility":"unlisted"}`
	if text := asText(got.Params); text != want || got.ID != posted.ID || len(got.Key) != 64 {
		t.Errorf("got %s with the key %q, want %s", text, got.Key, want)
	}
	if n := posted.Note; posted.Warning != "" || n == nil || n.Visibility != "home" || *n.CW != "careful" || len(n.Files) != 1 || !n.Poll.Closed {
		t.Errorf("got %s", asText(posted))
	}
	// What the author did not say is said all the same, or the settings of the
	// account would decide.
	f.mustPost(service.Post{Text: "hello", Visibility: misskey.VisibilityPublic})
	if text := asText(f.last().Params); text != `{"language":"id","sensitive":false,"spoiler_text":"","status":"hello","visibility":"public"}` {
		t.Errorf("got %s", text)
	}
}

// Requests are recognized by a hash of what they have, and scheduled posts are
// stored like this.
func TestPostsOfBeforeAreStillTheSame(t *testing.T) {
	t.Parallel()
	const want = `{"post":{"text":"a","cw":"","visibility":"public","recipientIds":null,"localOnly":false,"replyId":"","quoteId":"",` +
		`"fileIds":["f"],"poll":{"choices":["a","b"],"multiple":false,"openFor":0}},` +
		`"files":[{"id":"f","name":"n","description":"","sensitive":false}],"recipients":null}`
	got := asText(service.ScheduledContent{
		Post:  service.Post{Text: "a", Visibility: "public", FileIDs: []string{"f"}, Poll: &service.PostPoll{Choices: []string{"a", "b"}}},
		Files: []service.ScheduledFile{{ID: "f", Name: "n"}},
	})
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestMastodonNamesTheRecipients(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "bob"}, user{Acct: "eve@far.example"}, user{Acct: "carl"})
	bob, eve := f.id("bob"), f.id("eve@far.example")
	for _, c := range []struct {
		text, want string
		to         []string
	}{
		{"hello", "@bob @eve@far.example hello", []string{bob, eve}},
		{"hello @BOB!", "@eve@far.example hello @BOB!", []string{bob, eve}},
		{"@eve@far.example, hello", "@eve@far.example, hello", []string{eve}},
		// The server takes none of these for the name.
		{"a@bob /@bob =@bob @bob@far.example", "@bob a@bob /@bob =@bob @bob@far.example", []string{bob}},
		{"@bobby", "@bob @bobby", []string{bob}},
		{"", "@bob", []string{bob}},
		{"hello", "hello", nil},
		// To name oneself, or nobody that exists, tells nobody.
		{"@ali @nobody hello", "@bob @ali @nobody hello", []string{bob}},
	} {
		for _, visibility := range []misskey.Visibility{misskey.VisibilitySpecified, misskey.VisibilityPublic} {
			p := service.Post{Text: c.text, Visibility: visibility, RecipientIDs: c.to}
			if c.text == "" {
				p.FileIDs = []string{f.upload("a.png").ID}
			}
			posted := f.mustPost(p)
			got := f.last().Params
			if got["status"] != c.want || posted.Warning != "" {
				t.Errorf("%q: got %q and %q, want %q", c.text, got["status"], posted.Warning, c.want)
			}
			allowed, limited := got["allowed_mentions"]
			if limited != (visibility == misskey.VisibilitySpecified) || limited && asText(allowed) != asText(append([]string{"1"}, c.to...)) {
				t.Errorf("%q: the server may tell %v", c.text, allowed)
			}
		}
	}
	_, err := f.post(service.Post{Text: "a", Visibility: "specified", RecipientIDs: []string{"999"}})
	wantInputError(t, "a user who is gone", err, "recipients", "not exist any more")
}

func TestMastodonDirectPostsGoToNobodyElse(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "bob"}, user{Acct: "carl"}, user{Acct: "eve@far.example", Unknown: true})
	bob := f.id("bob")
	direct := func(text string) error {
		_, err := f.post(service.Post{Text: text, Visibility: "specified", RecipientIDs: []string{bob}})
		return err
	}
	f.mastodon.Calls()
	wantInputError(t, "another name", direct("ask @carl"), "text", "names @carl, who would get it")
	if calls := f.mastodon.Calls(); slices.Contains(calls, "POST /api/v1/statuses") {
		t.Errorf("the server was asked %v", calls)
	}
	// Of this one, only the server finds out when it is asked to post.
	wantInputError(t, "a name that the server did not know", direct("ask @eve@far.example"), "text", "names @eve@far.example, who")
	var many strings.Builder
	for i := range 30 {
		fmt.Fprintf(&many, "@nobody%d ", i)
	}
	wantInputError(t, "more names than are looked up", direct(many.String()+"@carl"), "text", "names more than 20 users")
	f.wantPosted("refused", 0)

	// The author hears of it if a server does not keep to it.
	f.mastodon.IgnoreAllowedMentions()
	posted := f.mustPost(service.Post{Text: "ask @eve@far.example", Visibility: "specified", RecipientIDs: []string{bob}})
	if !strings.Contains(posted.Warning, "users whom you did not choose: @eve@far.example.") || !strings.Contains(posted.Warning, "delete the post") {
		t.Errorf("got %q", posted.Warning)
	}
}

func TestMastodonTellsWhatTheServerChanged(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(user{Acct: "bob"})
	key, p := service.NewSubmissionKey(), service.Post{Text: "a", Visibility: "public"}
	f.mastodon.PostAs("unlisted")
	for _, when := range []string{"at once", "asked again"} {
		posted, err := f.Post(t.Context(), f.owner, f.c.ID, key, p)
		must(t, err)
		if want := `who can see the post: that is "quiet public" now, and not "public".`; !strings.Contains(posted.Warning, want) {
			t.Errorf("%s: got %q", when, posted.Warning)
		}
	}
	f.wantPosted("both", 1)
}

func TestMastodonPostsOnce(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.ForgetKeys() // mikao must not need them.
	ctx, p := t.Context(), service.Post{Text: "a", Visibility: "public"}
	key := service.NewSubmissionKey()
	var clicks sync.WaitGroup
	for range 8 {
		clicks.Go(func() {
			posted, err := f.Post(ctx, f.owner, f.c.ID, key, p)
			if err == nil && posted.ID == "" || err != nil && !errors.Is(err, service.ErrStillSending) {
				t.Errorf("got %+v, %v", posted, err)
			}
		})
	}
	clicks.Wait()
	f.wantPosted("a double click", 1)

	// The server has posted it, but the answer is lost.
	key = service.NewSubmissionKey()
	f.mastodon.FailAfter("/api/v1/statuses", http.StatusBadGateway)
	for range 2 {
		_, err := f.Post(ctx, f.owner, f.c.ID, key, p)
		wantError(t, "a lost answer", err, misskey.ErrOutcomeUnknown)
	}
	f.mastodon.FailAfter("/api/v1/statuses", 0)
	_, err := f.Post(ctx, f.owner, f.c.ID, key, p)
	wantError(t, "once the server answers again", err, misskey.ErrOutcomeUnknown)
	f.wantPosted("a lost answer", 2)

	// It was refused, so the same key can post.
	key = service.NewSubmissionKey()
	f.mastodon.Fail("/api/v1/statuses", http.StatusUnprocessableEntity)
	_, err = f.Post(ctx, f.owner, f.c.ID, key, p)
	wantError(t, "refused", err, misskey.ErrRefused)
	f.mastodon.Fail("/api/v1/statuses", 0)
	_, err = f.Post(ctx, f.owner, f.c.ID, key, p)
	must(t, err)
	f.wantPosted("after a refusal", 3)
}

func TestMastodonComposer(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	read := func(reply, quote string) service.Composer {
		t.Helper()
		c, err := f.ReadComposer(t.Context(), f.owner, f.c.ID, reply, quote)
		must(t, err)
		return c
	}
	c := read("", "")
	want := service.Limits{
		TextLimit: 500, URLLength: 23, FileLimit: 99 << 20, ImageLimit: 16 << 20, MaxFiles: 4, DescriptionLimit: 1500,
		MaxChoices: 4, ChoiceLimit: 50, PollsEnd: true, MinOpenFor: 300, MaxOpenFor: 2629746,
	}
	if c.Limits != want || c.Visibility != "public" || c.Defaults.Language != "en" || c.LocalNotes != service.LocalNotesLeave {
		t.Errorf("got %+v", c)
	}
	rules, err := f.ReadPostRules(t.Context(), f.owner, f.c.ID)
	must(t, err)
	if rules != c.PostRules {
		t.Errorf("got %+v, want %+v", rules, c.PostRules)
	}

	mentions := []any{
		map[string]any{"id": "1", "username": "ali", "acct": "ali"}, map[string]any{"id": "77", "username": "eve", "acct": "eve@far.example"},
	}
	in := func(visibility string) string {
		return f.mastodon.AddStatuses(status{By: "bob", HTML: "x", More: map[string]any{
			"visibility": visibility, "mentions": mentions, "quote_approval": map[string]any{"current_user": "automatic"},
		}})[0]
	}
	names := func(users []misskey.User) (list []string) {
		for _, u := range users {
			list = append(list, u.Username)
		}
		return list
	}
	for _, c := range []struct {
		of, set string
		want    misskey.Visibility
	}{
		{"public", "public", "public"},
		{"public", "private", "followers"},
		{"unlisted", "public", "home"},
		{"private", "unlisted", "followers"},
		{"direct", "public", "specified"},
		{"private", "direct", "specified"},
	} {
		f.mastodon.SetPreferences(c.set, true, "de")
		got := read(in(c.of), "")
		if got.Visibility != c.want || !got.Defaults.Sensitive || !slices.Equal(names(got.Target.Recipients), []string{"bob", "eve"}) {
			t.Errorf("a reply to a %s post, with %s: got %s for %v", c.of, c.set, got.Visibility, names(got.Target.Recipients))
		}
	}
	if got := read("", in("public")); !slices.Equal(names(got.Target.Recipients), []string{"bob"}) {
		t.Errorf("a quote: got %v", names(got.Target.Recipients))
	}
	f.mastodon.Fail("/api/v1/preferences", http.StatusInternalServerError)
	_, err = f.ReadComposer(t.Context(), f.owner, f.c.ID, "", "")
	wantError(t, "without the settings of the account", err, misskey.ErrUnavailable)
}

func TestMastodonRefusesInput(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	poll := func(openFor int, choices ...string) *service.PostPoll {
		return &service.PostPoll{Choices: choices, OpenFor: openFor}
	}
	for name, c := range map[string]struct {
		p           service.Post
		field, says string
	}{
		"too long":           {service.Post{Text: strings.Repeat("a", 480), CW: strings.Repeat("b", 21)}, "text", "501"},
		"warning alone":      {service.Post{CW: "a", FileIDs: []string{"1"}}, "cw", "needs a text"},
		"poll alone":         {service.Post{Poll: poll(300, "a", "b")}, "text", "missing"},
		"poll without end":   {service.Post{Text: "a", Poll: poll(0, "a", "b")}, "poll", "must have an end"},
		"short poll":         {service.Post{Text: "a", Poll: poll(299, "a", "b")}, "poll", "at least 5m"},
		"long poll":          {service.Post{Text: "a", Poll: poll(2629747, "a", "b")}, "poll", "30 days"},
		"many choices":       {service.Post{Text: "a", Poll: poll(300, "a", "b", "c", "d", "e")}, "poll", "2 to 4"},
		"many files":         {service.Post{FileIDs: []string{"1", "2", "3", "4", "5"}}, "files", "4"},
		"language":           {service.Post{Text: "a", Language: "x y"}, "language", "code"},
		"no visibility here": {service.Post{Text: "a", Visibility: "circle"}, "visibility", ""},
	} {
		if c.p.Visibility == "" {
			c.p.Visibility = "public"
		}
		_, err := f.post(c.p)
		wantInputError(t, name, err, c.field, c.says)
		wantInputError(t, name+", only checked", f.CheckPost(t.Context(), f.owner, f.c.ID, c.p), c.field, c.says)
		_, err = f.Schedule(t.Context(), f.owner, f.c.ID, service.NewSubmissionKey(), inAnHour(), scheduledWith(c.p))
		if err == nil {
			t.Errorf("%s: it was scheduled", name)
		}
	}
	f.wantPosted("all", 0)
	must(t, f.CheckPost(t.Context(), f.owner, f.c.ID, service.Post{Text: strings.Repeat("a", 476) + " https://example.com/" + strings.Repeat("a", 99), Visibility: "public"}))
	f.wantPosted("only checked", 0)

	// Without the details of the server, that decides.
	f = newReading(t)
	f.mastodon.Fail("/api/v2/instance", http.StatusInternalServerError)
	f.mustPost(service.Post{Text: strings.Repeat("a", 501), Visibility: "public"})
}

func scheduledWith(p service.Post) service.ScheduledContent {
	content := service.ScheduledContent{Post: p}
	for _, id := range p.FileIDs {
		content.Files = append(content.Files, service.ScheduledFile{ID: id, Name: "a"})
	}
	return content
}

func TestMastodonFiles(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	ctx, as, id := t.Context(), f.owner, f.c.ID
	file := f.upload("Red tulips.png")
	if file.Name != "Red tulips.png" || file.Type != "image/png" || file.KeptUntil == nil || time.Until(*file.KeptUntil).Round(time.Minute) != 24*time.Hour {
		t.Errorf("got %+v", file)
	}
	long := strings.Repeat("a", 1500)
	described, err := f.DescribeFile(ctx, as, id, file.ID, long, false)
	if err != nil || described.Comment != long {
		t.Errorf("got %+v, %v", described, err)
	}
	_, err = f.DescribeFile(ctx, as, id, file.ID, long+"a", false)
	wantInputError(t, "a long description", err, "description", "1500")
	_, err = f.DescribeFile(ctx, as, id, file.ID, "a", true)
	wantInputError(t, "one that is sensitive", err, "sensitive", "whole post")
	_, err = f.UploadFile(ctx, as, id, service.NewFile{Name: "a.JPG", Size: 16<<20 + 1, Content: strings.NewReader("")})
	wantInputError(t, "a large picture", err, "file", "16 MiB")
	_, err = f.UploadFile(ctx, as, id, service.NewFile{Name: "a.txt", Size: 1, Content: strings.NewReader("a")})
	wantError(t, "a type that the server does not take", err, service.ErrFileRefused)

	video := f.upload("a.mp4")
	post := func(files ...string) error {
		_, err := f.post(service.Post{Text: "a", Visibility: "public", FileIDs: files})
		return err
	}
	wantInputError(t, "a video and a picture", post(file.ID, video.ID), "files", "alone")
	must(t, post(video.ID))
	wantError(t, "a file that a post has", post(video.ID), service.ErrFileGone)
	f.wantPosted("a video", 1)

	// The server deletes it while mikao asks it to post.
	f.mastodon.Before("/api/v1/statuses", f.mastodon.ForgetFiles)
	wantError(t, "deleted at the last moment", post(file.ID), service.ErrFileGone)
	wantError(t, "deleted before", post(file.ID), service.ErrFileGone)
	f.wantPosted("without its file", 1)
}

func TestMastodonFilesTakeTime(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.SetSlowFiles(true)
	time.AfterFunc(1500*time.Millisecond, func() { f.mastodon.FinishFiles(true) })
	video := f.upload("a.mp4")
	if video.URL == "" {
		t.Errorf("the upload did not wait: %+v", video)
	}
	time.AfterFunc(500*time.Millisecond, func() { f.mastodon.FinishFiles(false) })
	_, err := f.UploadFile(t.Context(), f.owner, f.c.ID, service.NewFile{Name: "b.mp4", Size: 1, Content: strings.NewReader("a")})
	wantError(t, "a video that is broken", err, service.ErrFileRefused)
}

func TestMastodonActions(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	ctx, as, id := t.Context(), f.owner, f.c.ID
	note := f.mastodon.AddStatuses(status{By: "bob", HTML: "x", More: map[string]any{"visibility": "unlisted"}})[0]

	renote := func(visibility misskey.Visibility) service.Posted {
		t.Helper()
		posted, err := f.Renote(ctx, as, id, service.NewSubmissionKey(), note, visibility)
		must(t, err)
		return posted
	}
	first := renote("")
	if got := f.last().Params["visibility"]; got != "unlisted" || first.Warning != "" || first.Note.RenoteID != note {
		t.Errorf("got %v, %+v", got, first)
	}
	if again := renote("followers"); again.ID != first.ID || !strings.Contains(again.Warning, `"quiet public" now, and not "followers"`) {
		t.Errorf("got %+v", again)
	}
	_, err := f.Renote(ctx, as, id, service.NewSubmissionKey(), note, "public")
	wantInputError(t, "wider than the post", err, "visibility", "")
	if n := f.thread(note, "").Note; !n.Renoted || n.RenotesCount != 1 {
		t.Errorf("got %s", asText(n))
	}
	for range 2 {
		n, err := f.Unrenote(ctx, as, id, note)
		if err != nil || n == nil || n.Extra.Renoted || f.mastodon.Exists(first.ID) {
			t.Errorf("got %+v, %v", n, err)
		}
	}
	must(t, f.TakeBackRenote(ctx, as, id, renote("followers").ID))
	wantError(t, "a post that is no boost", f.TakeBackRenote(ctx, as, id, note), service.ErrNotOwnNote)

	f.mastodon.Calls()
	for _, heart := range []string{"\u2764", "\u2764\ufe0f"} {
		n, err := f.React(ctx, as, id, note, heart)
		if err != nil || n.MyReaction != "\u2764" || n.Reactions["\u2764"] != 1 {
			t.Errorf("got %+v, %v", n, err)
		}
	}
	n, err := f.Unreact(ctx, as, id, note)
	if err != nil || n.MyReaction != "" || len(n.Reactions) != 0 {
		t.Errorf("got %+v, %v", n, err)
	}
	for _, other := range []string{"\U0001f389", ":blob:"} {
		_, err := f.React(ctx, as, id, note, other)
		wantInputError(t, other, err, "reaction", "heart")
	}
	favourite := "POST /api/v1/statuses/" + note + "/favourite"
	f.wantCalls("favourites", favourite, favourite, "POST /api/v1/statuses/"+note+"/unfavourite")

	own := f.mustPost(service.Post{Text: "x", Visibility: "public"}).ID
	wantError(t, "somebody else's post", f.DeleteNote(ctx, as, id, note), service.ErrNotOwnNote)
	must(t, f.DeleteNote(ctx, as, id, own))
	if f.mastodon.Exists(own) {
		t.Error("it is still there")
	}
}

func TestMastodonVotes(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	poll := func(by, id string, more map[string]any) string {
		p := map[string]any{"id": id, "multiple": true, "options": []any{
			map[string]any{"title": "a", "votes_count": 0}, map[string]any{"title": "b", "votes_count": 0}, map[string]any{"title": "c", "votes_count": 0},
		}}
		for name, value := range more {
			p[name] = value
		}
		return f.mastodon.AddStatuses(status{By: by, HTML: "x", More: map[string]any{"poll": p}})[0]
	}
	vote := func(note string, choices ...int) (*misskey.Note, error) {
		return f.Vote(t.Context(), f.owner, f.c.ID, note, choices...)
	}
	open := poll("bob", "1", nil)
	_, err := vote(open, 0, 3)
	wantInputError(t, "a choice that does not exist", err, "choice", "")
	_, err = vote(open, 1, 1)
	wantInputError(t, "twice", err, "choice", "twice")
	_, err = vote(open)
	wantInputError(t, "none", err, "choice", "missing")
	n, err := vote(open, 0, 2)
	must(t, err)
	if c := n.Poll.Choices; !c[0].IsVoted || c[1].IsVoted || !c[2].IsVoted || !api.NewNote(*n).Poll.Closed {
		t.Errorf("got %+v", n.Poll)
	}
	_, err = vote(open, 1)
	wantError(t, "again", err, service.ErrAlreadyVoted)
	_, err = vote(poll("bob", "2", map[string]any{"expired": true}), 0)
	wantError(t, "too late", err, service.ErrPollEnded)
	_, err = vote(poll("ali", "3", map[string]any{"voted": true}), 0)
	wantInputError(t, "one's own", err, "note", "own polls")
}

func TestMastodonQuoting(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	by := func(who, visibility string, policy any) string {
		more := map[string]any{"visibility": visibility}
		if policy != nil {
			more["quote_approval"] = map[string]any{"current_user": policy}
		}
		return f.mastodon.AddStatuses(status{By: who, HTML: "x", More: more})[0]
	}
	quote := func(note string, visibility misskey.Visibility, to ...string) error {
		_, err := f.post(service.Post{Text: "a", Visibility: visibility, QuoteID: note, RecipientIDs: to})
		return err
	}
	for policy, want := range map[any]struct {
		quotable misskey.Quotable
		err      error
	}{
		"automatic": {"yes", nil}, "manual": {"asks", nil}, "unknown": {"asks", nil}, "denied": {"no", service.ErrNotToQuote},
		"later": {"no", service.ErrNotToQuote}, nil: {"no", service.ErrNotToQuote},
	} {
		note := by("bob", "public", policy)
		if got := f.thread(note, "").Note.Quotable; got != want.quotable {
			t.Errorf("%v: got %q", policy, got)
		}
		before := len(f.mastodon.Posted())
		err := quote(note, "public")
		_, composerErr := f.ReadComposer(t.Context(), f.owner, f.c.ID, "", note)
		if !errors.Is(err, want.err) || !errors.Is(composerErr, want.err) || (len(f.mastodon.Posted()) > before) != (want.err == nil) {
			t.Errorf("%v: got %v and %v", policy, err, composerErr)
		}
		// Boosting is another matter.
		_, err = f.Renote(t.Context(), f.owner, f.c.ID, service.NewSubmissionKey(), note, "")
		must(t, err)
	}
	wantInputError(t, "wider", quote(by("ali", "private", "automatic"), "public"), "visibility", "")
	must(t, quote(by("ali", "private", "automatic"), "followers"))
	wantError(t, "of a follower", quote(by("bob", "private", "automatic"), "followers"), service.ErrNotToPassOn)
	note := by("bob", "public", "automatic")
	wantInputError(t, "a direct one without its author", quote(note, "specified"), "recipients", "must include @bob")
	must(t, quote(note, "specified", f.id("bob")))
	must(t, quote(by("ali", "public", "automatic"), "specified"))
}

func TestMastodonSchedules(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	p := &planned{connected: f.connected, actor: f.owner, c: f.c}
	f.mastodon.SetPreferences("public", false, "id")
	bob := func() string { f.mastodon.AddUsers(user{Acct: "bob"}); return f.id("bob") }()
	content := service.ScheduledContent{
		Post:       service.Post{Text: "hello", Visibility: "specified", RecipientIDs: []string{bob}},
		Recipients: []service.ScheduledRecipient{{ID: bob, Username: "bob"}},
	}
	key, at := service.NewSubmissionKey(), inAnHour()
	var made service.ScheduledPost
	for range 2 { // Also after the language was filled in.
		again, err := f.Schedule(t.Context(), f.owner, f.c.ID, key, at, content)
		must(t, err)
		if !made.CreatedAt.IsZero() && made.ID != again.ID {
			t.Errorf("got %+v and %+v", made, again)
		}
		made = again
	}
	if got := made.Content.Post; got.Language != "id" || got.Text != "hello" {
		t.Errorf("got %+v", got)
	}
	// Its author has seen that one.
	f.mastodon.SetPreferences("public", false, "de")
	p.moveTo(made, time.Second)
	stop := p.run()
	p.wait("a direct post", made, service.ScheduledPosted)
	if got := f.last(); got.Params["status"] != "@bob hello" || got.Params["language"] != "id" || got.Key == "" {
		t.Errorf("got %+v", got)
	}

	// No clear answer.
	f.mastodon.FailAfter("/api/v1/statuses", http.StatusInternalServerError)
	lost := p.due(f.c, "lost", time.Second)
	p.wait("the post", lost, service.ScheduledUnknown)
	f.wantPosted("without an answer", 2)
	first := f.last().Key
	f.mastodon.FailAfter("/api/v1/statuses", 0)
	// If its owner is wrong, the server still knows better.
	_, err := f.ResolveScheduled(t.Context(), f.owner, f.c.ID, lost.ID, 0, false)
	must(t, err)
	p.wait("the post", lost, service.ScheduledPosted)
	stop()
	f.wantPosted("the same key", 2)
	if first == "" {
		t.Error("there is no key")
	}
}

func TestMastodonDeletesFilesOfScheduledPosts(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	p := &planned{connected: f.connected, actor: f.owner, c: f.c}
	schedule := func(at time.Time, files ...string) (service.ScheduledPost, error) {
		return f.Schedule(t.Context(), f.owner, f.c.ID, service.NewSubmissionKey(), at, scheduledWith(service.Post{Text: "a", Visibility: "public", FileIDs: files}))
	}
	f.mastodon.UploadedBefore(10 * time.Hour)
	old := f.upload("old.png")
	f.mastodon.UploadedBefore(0)
	fresh := f.upload("new.png")

	// An hour is left, as it can be sent so much later.
	until := time.Now().Add(13 * time.Hour)
	var expire *service.FilesExpireError
	_, err := schedule(until.Add(time.Minute), fresh.ID, old.ID)
	if !errors.As(err, &expire) || expire.Until.Sub(until).Abs() > time.Minute {
		t.Errorf("got %v", err)
	}
	wantInputError(t, "too late", err, "time", "a day after its upload")
	made, err := schedule(until.Add(-time.Minute), old.ID)
	must(t, err)
	_, err = f.EditScheduled(t.Context(), f.owner, f.c.ID, made.ID, 0, until.Add(time.Hour), *made.Content)
	if !errors.As(err, &expire) {
		t.Errorf("changed: got %v", err)
	}

	f.mastodon.ForgetFiles()
	p.moveTo(made, time.Second)
	stop := p.run()
	p.wait("a post without its file", made, service.ScheduledFailed)
	if got := p.now(made); got.Problem != "file_gone" || got.Content == nil {
		t.Errorf("got %+v", got)
	}
	_, err = f.RetryScheduled(t.Context(), f.owner, f.c.ID, made.ID, 0)
	must(t, err)
	p.until("it has failed again", func() bool {
		return p.now(made).Version > made.Version+3 || p.now(made).State == service.ScheduledFailed
	})
	stop()
	f.wantPosted("without its file", 0)
}

// Nothing is asked for that the token does not allow.
func TestMastodonWritingNeedsApproval(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	ctx, as, id := t.Context(), f.owner, f.c.ID
	note := f.mastodon.AddStatuses(status{By: "bob", HTML: "x"})[0]
	f.exec("UPDATE connections SET permissions_granted = '{read:account,read:notifications,write:notifications,write:following}'")
	c, err := f.GetConnection(ctx, as, id)
	must(t, err)
	if want := []misskey.Permission{"write:notes", "write:drive", "write:reactions", "write:votes"}; !slices.Equal(c.Lacks(), want) {
		t.Errorf("got %v", c.Lacks())
	}
	post := service.Post{Text: "x", Visibility: "public"}
	one := func(_ any, err error) error { return err }
	f.mastodon.Calls()
	for what, do := range map[string]func() error{
		"post":      func() error { return one(f.post(post)) },
		"check":     func() error { return f.CheckPost(ctx, as, id, post) },
		"rules":     func() error { return one(f.ReadPostRules(ctx, as, id)) },
		"boost":     func() error { return one(f.Renote(ctx, as, id, service.NewSubmissionKey(), note, "")) },
		"take back": func() error { return one(f.Unrenote(ctx, as, id, note)) },
		"delete":    func() error { return f.DeleteNote(ctx, as, id, note) },
		"favourite": func() error { return one(f.React(ctx, as, id, note, "\u2764")) },
		"vote":      func() error { return one(f.Vote(ctx, as, id, note, 0)) },
		"upload": func() error {
			return one(f.UploadFile(ctx, as, id, service.NewFile{Name: "a", Size: 1, Content: strings.NewReader("a")}))
		},
		"composer":  func() error { return one(f.ReadComposer(ctx, as, id, note, "")) },
		"recipient": func() error { return one(f.FindRecipient(ctx, as, id, "@bob")) },
		"schedule": func() error {
			return one(f.Schedule(ctx, as, id, service.NewSubmissionKey(), inAnHour(), contentOf(post)))
		},
	} {
		wantError(t, what, do(), service.ErrApprovalNeeded)
	}
	f.wantCalls("all that")
}

func TestMastodonEmojis(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.SetEmojis("blob", "hidden", "cat")
	list, err := f.ListEmojis(t.Context(), f.owner, f.c.ID)
	must(t, err)
	if len(list) != 2 || list[0].Name != "blob" || list[0].Category != "Blobs" || list[1].Name != "cat" {
		t.Errorf("got %+v", list)
	}
	// A server that is closed to strangers.
	f = newReading(t)
	f.mastodon.Fail("/api/v1/custom_emojis", http.StatusUnauthorized)
	if list, err := f.ListEmojis(t.Context(), f.owner, f.c.ID); err != nil || len(list) != 0 {
		t.Errorf("got %+v, %v", list, err)
	}
}

func TestWordsOfPosts(t *testing.T) {
	t.Parallel()
	const said = "The note was renoted. Notes, renotes and a renote: Renote it, not ed. Annotate @note."
	if got := service.WordsNotes.Say(said); got != said {
		t.Errorf("got %q", got)
	}
	if got, want := service.WordsPosts.Say(said), "The post was boosted. Posts, boosts and a boost: Boost it, not ed. Annotate @post."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := service.WordsPosts.SayInput(&service.InputError{Field: "text", Problem: "names @note"}), "text names @note"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
