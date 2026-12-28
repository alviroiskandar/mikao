package service_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func TestPostSendsEverything(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	file, err := f.UploadFile(t.Context(), actor, c.ID, service.NewFile{Name: "a.txt", Size: 3, Content: strings.NewReader("abc")})
	must(t, err)
	post := service.Post{
		Text: " hello ", CW: "careful", Visibility: misskey.VisibilitySpecified, RecipientIDs: []string{"iduma"}, LocalOnly: true,
		FileIDs: []string{file.ID}, Poll: &service.PostPoll{Choices: []string{"a", "b"}, Multiple: true, OpenFor: 3600},
	}
	// As a scheduler would have it.
	stored, err := json.Marshal(post)
	must(t, err)
	var read service.Post
	must(t, json.Unmarshal(stored, &read))
	if !reflect.DeepEqual(read, post) {
		t.Errorf("got %+v, want %+v", read, post)
	}
	posted, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), read)
	must(t, err)
	got := f.server.Posts()[0]
	end := time.UnixMilli(*got.Poll.ExpiresAt)
	if wait := time.Until(end); wait < 59*time.Minute || wait > time.Hour {
		t.Errorf("the poll ends at %v", end)
	}
	got.Poll.ExpiresAt = nil
	want := misskeytest.FakePost{
		ID: posted.ID, By: "ali", Text: " hello ", CW: "careful", Visibility: "specified", VisibleUserIDs: []string{"iduma"}, LocalOnly: true,
		FileIDs: []string{file.ID}, Poll: &misskeytest.FakePoll{Choices: []string{"a", "b"}, Multiple: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestPostRefusesInput(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	poll := func(choices ...string) *service.PostPoll { return &service.PostPoll{Choices: choices} }
	for name, test := range map[string]struct {
		change      func(*service.Post)
		field, says string
	}{
		"no text":           {func(p *service.Post) { p.Text = " \n" }, "text", "missing"},
		"mere quote":        {func(p *service.Post) { p.Text, p.QuoteID = "", "n1" }, "text", "missing"},
		"no visibility":     {func(p *service.Post) { p.Visibility = "" }, "visibility", ""},
		"visibility":        {func(p *service.Post) { p.Visibility = "all" }, "visibility", ""},
		"blank warning":     {func(p *service.Post) { p.CW = " " }, "cw", "blank"},
		"long warning":      {func(p *service.Post) { p.CW = strings.Repeat("ü", 101) }, "cw", "100"},
		"recipients":        {func(p *service.Post) { p.RecipientIDs = []string{"a"} }, "recipients", "direct"},
		"reply":             {func(p *service.Post) { p.ReplyID = "a/b" }, "reply", ""},
		"quote":             {func(p *service.Post) { p.QuoteID = "a/b" }, "quote", ""},
		"same file twice":   {func(p *service.Post) { p.FileIDs = []string{"a", "a"} }, "files", ""},
		"file":              {func(p *service.Post) { p.FileIDs = []string{""} }, "files", ""},
		"files":             {func(p *service.Post) { p.FileIDs = make([]string, 17) }, "files", "16"},
		"one choice":        {func(p *service.Post) { p.Poll = poll("a") }, "poll", "2 to 10"},
		"empty choice":      {func(p *service.Post) { p.Poll = poll("a", " ") }, "poll", "empty"},
		"same choice twice": {func(p *service.Post) { p.Poll = poll("a", "a") }, "poll", "twice"},
		"long choice":       {func(p *service.Post) { p.Poll = poll("a", strings.Repeat("b", 51)) }, "poll", "50"},
		"past end":          {func(p *service.Post) { p.Poll = poll("a", "b"); p.Poll.OpenFor = -1 }, "poll", "open"},
	} {
		post := public("hello")
		test.change(&post)
		_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), post)
		wantInputError(t, name, err, test.field, test.says)
	}
	for _, key := range []string{"", "short", strings.Repeat("a", 65), "with a space in the middle"} {
		_, err := f.Post(t.Context(), actor, c.ID, key, public("hello"))
		wantInputError(t, key, err, "key", "")
	}
	_, err := f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), "n1", misskey.VisibilitySpecified)
	wantInputError(t, "direct renote", err, "visibility", "")
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestTextLimitIsTheServers(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	// Without an answer, the server decides.
	f.server.Fail("meta", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("12345678"))
	must(t, err)

	f.other.SetLimits(5, 0)
	d, _ := f.connect(alice, f.other, "ali")
	_, err = f.Post(t.Context(), actor, d.ID, service.NewSubmissionKey(), public("\U0001f44d2345"))
	must(t, err)
	_, err = f.Post(t.Context(), actor, d.ID, service.NewSubmissionKey(), public("123456"))
	wantInputError(t, "too long", err, "text", "allows 5")
	wantPosts(t, "limited", f.other, "ali: \U0001f44d2345")
}

// addNotes makes one note of each visibility by uma and one by ali, and
// returns the ids as "uma public" and so on.
func addOfEach(server *misskeytest.Fake) map[string]string {
	ids := map[string]string{}
	for _, by := range []string{"uma", "ali"} {
		for _, visibility := range misskey.VisibilityPublic.Values() {
			ids[by+" "+visibility] = server.AddNotes(misskeytest.FakeNote{By: by, Text: visibility, More: map[string]any{"visibility": visibility}})[0]
		}
	}
	return ids
}

// Nobody gets to see a reply or quote who may not see the note it is about.
func TestAudience(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	ids := addOfEach(f.server)
	all := misskey.VisibilityPublic.Values()
	for name, noteID := range ids {
		by, visibility, _ := strings.Cut(name, " ")
		rank := slices.Index(all, visibility)
		quotable := rank < 2 || visibility == "followers" && by == "ali"

		composer, err := f.ReadComposer(t.Context(), actor, c.ID, noteID, "")
		must(t, err)
		if got := composer.Target.Visibilities; fmt.Sprint(got) != fmt.Sprint(all[rank:]) {
			t.Errorf("%s: a reply can be %v", name, got)
		}
		composer, err = f.ReadComposer(t.Context(), actor, c.ID, "", noteID)
		if quotable {
			must(t, err)
			if got := composer.Target.Visibilities; fmt.Sprint(got) != fmt.Sprint(all[rank:]) {
				t.Errorf("%s: a quote can be %v", name, got)
			}
		} else {
			wantError(t, name+", quoted", err, service.ErrNotToPassOn)
		}

		for i, wanted := range all {
			post := service.Post{Text: "x", Visibility: misskey.Visibility(wanted), ReplyID: noteID}
			_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), post)
			if i >= rank {
				must(t, err)
			} else {
				wantInputError(t, name+", reply "+wanted, err, "visibility", "wider")
			}
			post.ReplyID, post.QuoteID = "", noteID
			_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), post)
			switch {
			case !quotable:
				wantError(t, name+", quote "+wanted, err, service.ErrNotToPassOn)
			case i >= rank:
				must(t, err)
			default:
				wantInputError(t, name+", quote "+wanted, err, "visibility", "wider")
			}
		}

		posted, err := f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), noteID, "")
		if !quotable {
			wantError(t, name+", renoted", err, service.ErrNotToPassOn)
			continue
		}
		must(t, err)
		if got := posted.Note; string(got.Visibility) != visibility || !got.IsPureRenote() {
			t.Errorf("%s: got the renote %+v", name, got)
		}
		_, err = f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), noteID, misskey.VisibilityPublic)
		if visibility == "public" {
			must(t, err)
		} else {
			wantInputError(t, name+", renoted for all", err, "visibility", "wider")
		}
		// A renote itself can neither be renoted nor replied to.
		_, err = f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), posted.ID, "")
		wantInputError(t, name+", renote of a renote", err, "note", noteID)
	}
}

func TestAudienceOfSpecialNotes(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	ids := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "local", More: map[string]any{"localOnly": true}},
		misskeytest.FakeNote{By: "uma", Text: "in a channel", More: map[string]any{"channel": map[string]string{"id": "c", "name": "Cooking"}}},
		misskeytest.FakeNote{By: "uma", Text: "hidden", OnlyFor: "bo"},
		misskeytest.FakeNote{By: "uma", Text: "strange", More: map[string]any{"visibility": "new"}},
	)
	reply := func(to string, visibility misskey.Visibility) error {
		_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), service.Post{Text: "x", Visibility: visibility, ReplyID: to})
		return err
	}
	must(t, reply(ids[0], misskey.VisibilityPublic))
	if posts := f.server.Posts(); !posts[0].LocalOnly {
		t.Errorf("a reply to a local note leaves the server: %+v", posts[0])
	}
	// Misskey would publish a direct reply in a channel.
	wantInputError(t, "direct reply in a channel", reply(ids[1], misskey.VisibilitySpecified), "visibility", "channel")
	must(t, reply(ids[1], misskey.VisibilityPublic))
	composer, err := f.ReadComposer(t.Context(), actor, c.ID, ids[1], "")
	must(t, err)
	if got := composer.Target; len(got.Visibilities) != 1 || got.Visibilities[0] != misskey.VisibilityPublic || !got.LocalOnly || len(got.Recipients) != 0 {
		t.Errorf("got %+v", got)
	}
	wantError(t, "hidden", reply(ids[2], misskey.VisibilitySpecified), service.ErrNoteHidden)
	wantInputError(t, "unknown visibility", reply(ids[3], misskey.VisibilityFollowers), "visibility", "wider")
	wantError(t, "missing", reply("n9", misskey.VisibilityPublic), misskey.ErrNotFound)
	if n := len(f.server.Posts()); n != 2 {
		t.Errorf("%d notes were posted", n)
	}
}

func recipientNames(c service.Composer) []string {
	names := []string{}
	for _, u := range c.Target.Recipients {
		names = append(names, u.Username)
	}
	return names
}

func TestReadComposer(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	f.server.SetLimits(3000, 5<<20)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	composer, err := f.ReadComposer(t.Context(), actor, c.ID, "", "")
	must(t, err)
	if composer.TextLimit != 3000 || composer.FileLimit != 5<<20 || composer.Target != nil {
		t.Errorf("got %+v", composer)
	}

	direct := func(by string, to ...string) string {
		return f.server.AddNotes(misskeytest.FakeNote{By: by, Text: "x", More: map[string]any{"visibility": "specified", "visibleUserIds": to}})[0]
	}
	open := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x"}, misskeytest.FakeNote{By: "ali", Text: "x"})
	many := []string{}
	for i := range 25 {
		many = append(many, fmt.Sprintf("idu%d", i))
	}
	for name, test := range map[string]struct {
		note    string
		want    []string
		omitted int
	}{
		"public":            {open[0], []string{"uma"}, 0},
		"one's own":         {open[1], []string{}, 0},
		"direct":            {direct("uma", "idali", "idvic", "iduma"), []string{"uma", "vic"}, 0},
		"one's own, direct": {direct("ali", "idvic", "idali"), []string{"vic"}, 0},
	} {
		composer, err := f.ReadComposer(t.Context(), actor, c.ID, test.note, "")
		must(t, err)
		if got := recipientNames(composer); !slices.Equal(got, test.want) || composer.Target.Omitted != test.omitted || composer.Target.Note.ID != test.note {
			t.Errorf("%s: got %v and %d more", name, got, composer.Target.Omitted)
		}
	}
	composer, err = f.ReadComposer(t.Context(), actor, c.ID, direct("uma", many...), "")
	must(t, err)
	if len(composer.Target.Recipients) != 21 || composer.Target.Omitted != 5 {
		t.Errorf("got %v and %d more", recipientNames(composer), composer.Target.Omitted)
	}
	// Somebody whose name is not known cannot be checked.
	f.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusInternalServerError})
	_, err = f.ReadComposer(t.Context(), actor, c.ID, direct("uma", "idyan"), "")
	wantError(t, "without names", err, misskey.ErrUnavailable)
	f.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusNotFound, Code: "NO_SUCH_USER"})
	composer, err = f.ReadComposer(t.Context(), actor, c.ID, direct("uma", "idzoe"), "")
	must(t, err)
	if composer.Target.Omitted != 1 {
		t.Errorf("got %+v", composer.Target)
	}
	_, err = f.ReadComposer(t.Context(), actor, c.ID, "a", "b")
	wantInputError(t, "both", err, "quote", "")
}

// What the composer offers must be what Post accepts, and be there without the
// server's details too.
func TestComposerLimits(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	want := service.Limits{
		CWLimit: service.MaxCW, FileLimit: 1 << 30, MaxFiles: service.MaxFiles, DescriptionLimit: service.MaxDescription,
		MaxChoices: service.MaxPollChoices, ChoiceLimit: service.MaxPollChoice,
	}
	read := func() service.Limits {
		composer, err := f.ReadComposer(t.Context(), service.AsUser(alice.ID), c.ID, "", "")
		must(t, err)
		return composer.Limits
	}
	f.server.SetDown(true)
	if got := read(); got != want {
		t.Errorf("without the server: got %+v", got)
	}

	other, _ := f.connect(alice, f.other, "ali")
	f.other.SetLimits(3000, 5<<20)
	c = other
	want.TextLimit, want.FileLimit = 3000, 5<<20
	if got := read(); got != want {
		t.Errorf("got %+v", got)
	}
}

// Slow details of a server do not hold up the composer.
func TestComposerDoesNotWaitForLimits(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	release := make(chan struct{})
	defer close(release)
	f.server.Before("meta", func() { <-release })
	start := time.Now()
	composer, err := f.ReadComposer(t.Context(), service.AsUser(alice.ID), c.ID, "", "")
	must(t, err)
	if took := time.Since(start); took > 3*service.DetailsWait || composer.TextLimit != 0 || composer.FileLimit <= 0 {
		t.Errorf("got %+v after %v", composer, took)
	}
}

func TestFindRecipient(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	for _, name := range []string{"@uma", "uma", " @uma@" + f.server.Host, "@uma@remote.example"} {
		user, err := f.FindRecipient(t.Context(), actor, c.ID, name)
		if err != nil || user.ID != "iduma" {
			t.Errorf("%s: got %+v, %v", name, user, err)
		}
	}
	for _, name := range []string{"", "@", "a b", "@uma@", "@uma@a/b", "@uma@b@c"} {
		_, err := f.FindRecipient(t.Context(), actor, c.ID, name)
		wantInputError(t, name, err, "name", "")
	}
	f.server.Fail("users/show", misskeytest.FakeFailure{Status: http.StatusNotFound, Code: "NO_SUCH_USER"})
	_, err := f.FindRecipient(t.Context(), actor, c.ID, "@nobody")
	wantError(t, "nobody", err, misskey.ErrNotFound)
}

func TestWritingNeedsTheOwner(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, admin := f.add("alice", authz.User), f.add("root", authz.Superadmin)
	c, _ := f.connect(alice, f.server, "ali")
	note := f.server.AddNotes(misskeytest.FakeNote{By: "ali", Text: "x"})[0]
	attempts := func(actor service.Actor) map[string]error {
		ctx, key, errs := t.Context(), service.NewSubmissionKey, map[string]error{}
		_, errs["post"] = f.Post(ctx, actor, c.ID, key(), public("x"))
		_, errs["renote"] = f.Renote(ctx, actor, c.ID, key(), note, "")
		_, errs["react"] = f.React(ctx, actor, c.ID, note, "👍")
		_, errs["unreact"] = f.Unreact(ctx, actor, c.ID, note)
		_, errs["vote"] = f.Vote(ctx, actor, c.ID, note, 0)
		_, errs["upload"] = f.UploadFile(ctx, actor, c.ID, service.NewFile{Size: 1, Content: strings.NewReader("a")})
		_, errs["describe"] = f.DescribeFile(ctx, actor, c.ID, "f1", "", true)
		_, errs["composer"] = f.ReadComposer(ctx, actor, c.ID, "", "")
		_, errs["recipient"] = f.FindRecipient(ctx, actor, c.ID, "@uma")
		errs["delete"] = f.DeleteNote(ctx, actor, c.ID, note)
		errs["take back"] = f.TakeBackRenote(ctx, actor, c.ID, note)
		return errs
	}
	for name, err := range attempts(service.AsUser(admin.ID)) {
		wantError(t, name, err, service.ErrNotFound)
	}
	f.disable(service.AsUser(alice.ID), c)
	for name, err := range attempts(service.AsUser(alice.ID)) {
		wantError(t, name, err, service.ErrDisabled)
	}
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}
