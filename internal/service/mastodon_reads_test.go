package service_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// reading is a mikao in which alice has connected the account ali on a
// Mastodon server.
type reading struct {
	*withMastodon
	owner service.Actor
	c     service.Connection
	token string
}

func newReading(t *testing.T) *reading {
	t.Helper()
	f := newWithMastodon(t)
	alice := f.add("alice", authz.User)
	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "1", Username: "ali"})
	c, token := f.connectMastodon(alice, f.mastodon, "ali")
	f.mastodon.Calls()
	return &reading{f, service.AsUser(alice.ID), c, token}
}

type status = mastodontest.FakeStatus

func (f *reading) timeline(name service.TimelineName, r service.NotesRequest) api.NotePage {
	f.t.Helper()
	page, err := f.ReadTimeline(f.t.Context(), f.owner, f.c.ID, name, r)
	must(f.t, err)
	return api.NewNotePage(page)
}

func (f *reading) thread(id, after string) api.Thread {
	f.t.Helper()
	found, err := f.ReadThread(f.t.Context(), f.owner, f.c.ID, id, after)
	must(f.t, err)
	return api.NewThread(found)
}

func (f *reading) wantCalls(what string, want ...string) {
	f.t.Helper()
	got := f.mastodon.Calls()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Errorf("%s asked for %v, want %v", what, got, want)
	}
}

func ids(notes []api.Note) []string {
	list := []string{}
	for _, n := range notes {
		list = append(list, n.ID)
	}
	return list
}

func wantShown(t *testing.T, what string, notes []api.Note, want ...string) {
	t.Helper()
	if got := ids(notes); !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func asText(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestMastodonPosts(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(mastodontest.FakeUser{Acct: "bob@пример.example", More: map[string]any{
		"display_name": ":blob: Bob", "username": "alice", "emojis": []any{map[string]any{"shortcode": "blob", "url": "https://media.example/blob.png"}},
	}})
	two, three := 2, 3
	posts := f.mastodon.AddStatuses(
		status{By: "bob@пример.example", HTML: "<p>first</p>", More: map[string]any{
			"visibility": "unlisted", "spoiler_text": "**careful** $[x2 :blob:]", "sensitive": true, "edited_at": "2026-12-28T10:00:00.000Z",
			"favourites_count": 3, "favourited": true, "reblogs_count": 2, "reblogged": true,
			"media_attachments": []any{
				map[string]any{"id": "1", "type": "image", "url": "https://media.example/a.PNG?x=1", "preview_url": "https://media.example/s.png", "description": "A sun", "meta": map[string]any{"original": map[string]any{"width": 30, "height": 20}}},
				map[string]any{"id": "2", "type": "gifv", "url": "https://media.example/b.mov"},
				map[string]any{"id": "3", "type": "image", "url": nil, "remote_url": "https://far.example/c.png", "preview_url": "https://far.example/d.png"},
				map[string]any{"id": "4", "type": "hologram", "url": "https://media.example/e"},
			},
			"poll": map[string]any{
				"id": "1", "expires_at": "2026-12-30T10:00:00.000Z", "multiple": true, "voters_count": two, "own_votes": []int{1},
				"options": []any{map[string]any{"title": "a", "votes_count": 0}, map[string]any{"title": "b", "votes_count": three}},
			},
		}},
		status{By: "ali", HTML: "<p>hidden votes</p>", More: map[string]any{
			"visibility": "circle", "poll": map[string]any{"id": "2", "options": []any{map[string]any{"title": "a", "votes_count": nil}}},
		}},
	)
	f.mastodon.AddStatuses(status{By: "ali", Boosts: posts[0], More: map[string]any{"visibility": "private"}})
	page := f.timeline(service.TimelineHome, service.NotesRequest{})
	f.wantCalls("a timeline without replies", "/api/v1/timelines/home")
	if len(page.Items) != 3 {
		t.Fatalf("got %d", len(page.Items))
	}
	boost, votes, first := page.Items[0], page.Items[1], page.Items[2]
	if boost.Renote == nil || boost.Renote.ID != posts[0] || boost.Renote.Note == nil || boost.Content != nil || boost.Visibility != "followers" {
		t.Errorf("a boost: got %s", asText(boost))
	}
	// The address of the author counts, and not what else they are called.
	if a := first.Author; a.Username != "bob" || a.Host != "xn--e1afmkfd.example" || a.Name != ":blob: Bob" || a.Emojis["blob"] != "https://media.example/blob.png" {
		t.Errorf("the author: got %+v", a)
	}
	if first.Visibility != "home" || *first.CW != "**careful** $[x2 :blob:]" || first.Text != "first" || len(first.Content) != 1 ||
		first.EditedAt == nil || !first.EditedAt.Equal(time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)) || !first.Renoted || first.RenotesCount != 2 {
		t.Errorf("got %s", asText(first))
	}
	if r := first.Reactions; len(r) != 1 || r[0].Count != 3 || !r[0].Mine || r[0].Reaction != "\u2764" || first.Accepts != api.AcceptsLikes {
		t.Errorf("the favourites: got %+v", r)
	}
	var files []string
	for _, file := range first.Files {
		files = append(files, fmt.Sprint(file.Type, " ", file.Name, " ", file.URL, " ", file.ThumbnailURL, " ", file.Sensitive, " ", file.Width))
	}
	if want := []string{
		"image/png a.PNG https://media.example/a.PNG?x=1 https://media.example/s.png true 30",
		"video/* b.mov https://media.example/b.mov  true 0",
		// Nothing of a server that the account's does not copy from loads.
		"application/octet-stream c.png https://far.example/c.png  true 0",
		"application/octet-stream e https://media.example/e  true 0",
	}; !slices.Equal(files, want) {
		t.Errorf("the files: got\n%s", strings.Join(files, "\n"))
	}
	if p := first.Poll; !p.Multiple || p.VotesHidden || *p.Voters != 2 || p.Choices[0].Mine || !p.Choices[1].Mine || p.Choices[1].Votes != 3 {
		t.Errorf("the poll: got %s", asText(p))
	}
	if !votes.Poll.VotesHidden || votes.Poll.Voters != nil || votes.Visibility != "specified" {
		t.Errorf("got %s", asText(votes))
	}
}

func TestMastodonTimelines(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	var all []string
	for i := range 45 {
		all = append(all, f.mastodon.AddStatuses(status{By: "bob", HTML: fmt.Sprint(i)})...)
	}
	slices.Reverse(all)
	page := f.timeline(service.TimelineHome, service.NotesRequest{Limit: 30})
	wantShown(t, "the newest", page.Items, all[:30]...)
	f.wantCalls("the newest", "/api/v1/timelines/home")
	older := f.timeline(service.TimelineHome, service.NotesRequest{Limit: 30, Until: *page.Next})
	wantShown(t, "older ones", older.Items, all[30:]...)
	if end := f.timeline(service.TimelineHome, service.NotesRequest{Until: *older.Next}); end.Next != nil || len(end.Items) != 0 {
		t.Errorf("the end: got %s", asText(end))
	}
	f.mastodon.Calls()
	// Directly after a post, and in one call, whatever is newest.
	newer := f.timeline(service.TimelineHome, service.NotesRequest{Limit: 2, Since: all[44]})
	wantShown(t, "what follows", newer.Items, all[42], all[43])
	f.wantCalls("what follows", "/api/v1/timelines/home")
	if *newer.Newer != all[42] {
		t.Errorf("goes on after %s", *newer.Newer)
	}
	if nothing := f.timeline(service.TimelineHome, service.NotesRequest{Since: all[0]}); len(nothing.Items) != 0 || *nothing.Newer != all[0] {
		t.Errorf("nothing newer: got %s", asText(nothing))
	}
	if most := f.timeline(service.TimelineHome, service.NotesRequest{Limit: 100}); len(most.Items) != 40 || most.Next == nil {
		t.Errorf("got %d", len(most.Items))
	}

	far := f.mastodon.AddStatuses(status{By: "eve@far.example", HTML: "x"})[0]
	if got := f.timeline(service.TimelineLocal, service.NotesRequest{}); got.Items[0].ID != all[0] {
		t.Error("the local timeline has others")
	}
	if got := f.timeline(service.TimelineGlobal, service.NotesRequest{}); got.Items[0].ID != far {
		t.Error("the global timeline lacks others")
	}
	_, err := f.ReadTimeline(t.Context(), f.owner, f.c.ID, service.TimelineSocial, service.NotesRequest{})
	wantError(t, "the social timeline", err, service.ErrNoTimeline)

	f.mastodon.SetPreparing(true)
	if !f.timeline(service.TimelineHome, service.NotesRequest{}).Preparing {
		t.Error("does not say that the timeline is being prepared")
	}
}

func TestMastodonTimelinesThatAreOff(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		local, remote         string
		localError, globalErr error
	}{
		{"disabled", "disabled", service.ErrTimelineOff, service.ErrTimelineOff},
		{"disabled", "public", service.ErrTimelineOff, nil},
		{"public", "disabled", nil, nil},
		{"authenticated", "authenticated", nil, nil},
	} {
		f := newReading(t)
		f.mastodon.SetFeeds(c.local, c.remote)
		for name, want := range map[service.TimelineName]error{service.TimelineLocal: c.localError, service.TimelineGlobal: c.globalErr} {
			_, err := f.ReadTimeline(t.Context(), f.owner, f.c.ID, name, service.NotesRequest{})
			if want != nil {
				wantError(t, string(name), err, want)
			} else if err != nil {
				t.Errorf("%s with %+v: %v", name, c, err)
			}
		}
	}
	// An account with a role that may read it all the same sees it.
	f := newReading(t)
	f.mastodon.SetFeeds("disabled", "disabled")
	f.mastodon.AddStatuses(status{By: "bob", HTML: "x"})
	_, err := f.ReadTimeline(t.Context(), f.owner, f.c.ID, service.TimelineLocal, service.NotesRequest{})
	wantError(t, "local", err, service.ErrTimelineOff)
}

func TestMastodonFilters(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	filtered := func(action string, contexts ...string) map[string]any {
		return map[string]any{"filtered": mastodontest.Filtered("No "+action, action, contexts...)}
	}
	media := filtered("blur", "home")
	media["media_attachments"] = []any{map[string]any{"id": "1", "type": "image", "url": "https://media.example/a.png"}}
	posts := f.mastodon.AddStatuses(
		status{By: "bob", HTML: "secret words", More: filtered("hide", "home", "public")},
		status{By: "bob", HTML: "warned", More: filtered("warn", "home")},
		status{By: "bob", HTML: "elsewhere", More: filtered("hide", "notifications", "account")},
		status{By: "bob", HTML: "media", More: media},
		status{By: "ali", HTML: "my own", More: filtered("hide", "home")},
		status{By: "bob", HTML: "invented", More: filtered("explode", "home")},
	)
	f.mastodon.AddStatuses(status{By: "eve", Boosts: posts[0]})
	quoting := f.mastodon.AddStatuses(status{By: "eve", HTML: "look", Quotes: posts[0]}, status{By: "eve", HTML: "reply", ReplyTo: posts[0]})

	page := f.timeline(service.TimelineHome, service.NotesRequest{})
	wantShown(t, "home", page.Items, quoting[1], quoting[0], posts[5], posts[4], posts[3], posts[2], posts[1])
	// It goes on after what is left out.
	if *page.Next != posts[0] {
		t.Errorf("goes on before %s", *page.Next)
	}
	if text := asText(page); strings.Contains(text, "secret") {
		t.Errorf("a hidden post leaves the service: %s", text)
	}
	for i, want := range map[int]string{
		2: `{"by":["No explode"],"hidden":false}`, 3: "null", 4: "null", 5: "null", 6: `{"by":["No warn"],"hidden":false}`,
	} {
		if got := asText(page.Items[i].Filtered); got != want {
			t.Errorf("%s: got %s, want %s", page.Items[i].Text, got, want)
		}
	}
	if !page.Items[4].Files[0].Sensitive {
		t.Error("the file is not covered")
	}
	for _, inside := range []*api.NoteRef{page.Items[1].Renote, page.Items[0].Reply} {
		if inside.Note == nil || !inside.Note.Filtered.Hidden || inside.Note.Author.Username != "" || inside.Deleted {
			t.Errorf("inside another one: got %s", asText(inside))
		}
	}
	if local := f.timeline(service.TimelineLocal, service.NotesRequest{}); slices.Contains(ids(local.Items), posts[0]) || !slices.Contains(ids(local.Items), posts[1]) {
		t.Errorf("local: got %v", ids(local.Items))
	}
	notes, err := f.ReadUserNotes(t.Context(), f.owner, f.c.ID, service.UserRef{Name: service.UserName{Username: "bob"}}, true, service.NotesRequest{})
	must(t, err)
	if got := ids(api.NewNotePage(notes).Items); slices.Contains(got, posts[2]) || !slices.Contains(got, posts[0]) {
		t.Errorf("the posts of a user: got %v", got)
	}
}

func TestMastodonFiltersInThreads(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	hide := map[string]any{"filtered": mastodontest.Filtered("No", "hide", "thread")}
	first := f.mastodon.AddStatuses(status{By: "bob", HTML: "secret first", More: hide})[0]
	top := f.mastodon.AddStatuses(status{By: "bob", HTML: "secret top", ReplyTo: first, More: hide})[0]
	replies := f.mastodon.AddStatuses(
		status{By: "bob", HTML: "secret leaf", ReplyTo: top, More: hide}, status{By: "eve", HTML: "secret, with a reply", ReplyTo: top, More: hide},
	)
	below := f.mastodon.AddStatuses(status{By: "ali", HTML: "below", ReplyTo: replies[1]})[0]

	thread := f.thread(top, "")
	// Somebody has asked for this one, so it is only covered.
	if thread.Note.Text != "secret top" || thread.Note.Filtered == nil || thread.Note.Filtered.Hidden {
		t.Errorf("the post: got %s", asText(thread.Note))
	}
	if a := thread.Ancestors; len(a) != 1 || !a[0].Filtered.Hidden || a[0].Text != "" {
		t.Errorf("above: got %s", asText(a))
	}
	if got, want := asText(thread.Ancestors[0]), `{"id":"`+first+`","createdAt":"`; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, `Z",`+
		`"author":{"id":"","username":"","host":"","name":"","avatarUrl":"","isBot":false,"emojis":{}},"hidden":false,"visibility":"specified","localOnly":false,`+
		`"channel":"","url":"","cw":null,"text":"","emojis":{},"files":[],"hasPoll":false,"poll":null,"reply":null,"renote":null,"repliesCount":0,"renotesCount":0,`+
		`"reactions":[],"accepts":"likes","content":[],"filtered":{"by":["No"],"hidden":true}}`) {
		t.Errorf("a hidden post: got %s", got)
	}
	// One without replies is gone. The other keeps its place, but nothing else.
	items := thread.Replies.Items
	if len(items) != 1 || items[0].Note.ID != replies[1] || !items[0].Note.Filtered.Hidden || items[0].Replies.Items[0].Note.ID != below {
		t.Errorf("the replies: got %s", asText(items))
	}
	if text := asText([]any{thread.Ancestors, thread.Replies}); strings.Contains(text, "secret") || strings.Contains(text, "eve") {
		t.Errorf("hidden posts leave the service: %s", text)
	}
}

func TestMastodonQuotes(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	quoted := f.mastodon.AddStatuses(status{By: "eve", HTML: "secret"})[0]
	link := `<p class="quote-inline">RE: <a href="https://a.example/1">https://a.example/1</a></p>`
	for state, want := range map[string]misskey.QuoteState{
		"accepted": "", "pending": "pending", "rejected": "refused", "revoked": "refused", "deleted": "deleted",
		"muted_account": "muted", "blocked_account": "muted", "blocked_domain": "muted", "unauthorized": "unavailable", "invented": "unavailable",
	} {
		id := f.mastodon.AddStatuses(status{By: "bob", HTML: link, Quotes: quoted, QuoteState: state})[0]
		note := f.thread(id, "").Note
		if note.QuoteState != want || (note.Renote != nil) != (state == "accepted") {
			t.Errorf("%s: got %s", state, asText(note))
		}
		if shown := strings.Contains(asText(note), "secret"); shown != (state == "accepted") {
			t.Errorf("%s: the quoted post shows: %v", state, shown)
		}
		// The link for programs without quotes goes if the quote is there. The
		// post still is no mere boost.
		if hasLink := strings.Contains(note.Text, "RE:"); hasLink == (state == "accepted") || note.Content == nil {
			t.Errorf("%s: got the text %q", state, note.Text)
		}
	}
	nested := f.mastodon.AddStatuses(status{By: "bob", HTML: "x", More: map[string]any{"quote": map[string]any{"state": "accepted", "quoted_status_id": quoted}}})[0]
	if r := f.thread(nested, "").Note.Renote; r == nil || r.ID != quoted || r.Deleted || r.Note != nil {
		t.Errorf("only the id: got %s", asText(r))
	}
}

func TestMastodonReplies(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	first := f.mastodon.AddStatuses(status{By: "bob", HTML: "first"}, status{By: "eve", HTML: "private", OnlyFor: "eve"})
	replies := f.mastodon.AddStatuses(status{By: "ali", HTML: "a", ReplyTo: first[0]}, status{By: "ali", HTML: "b", ReplyTo: first[1]}, status{By: "ali", HTML: "c", ReplyTo: first[0]})
	page := f.timeline(service.TimelineHome, service.NotesRequest{})
	f.wantCalls("a timeline with replies", "/api/v1/timelines/home", "/api/v1/statuses")
	for i, id := range []string{replies[2], replies[1], replies[0]} {
		reply := page.Items[i].Reply
		if page.Items[i].ID != id || reply == nil || reply.Deleted || (reply.Note == nil) != (id == replies[1]) {
			t.Errorf("got %s", asText(page.Items[i]))
		}
	}
	// It is of use without them.
	f.mastodon.Fail("/api/v1/statuses", 500)
	if page := f.timeline(service.TimelineHome, service.NotesRequest{}); page.Items[0].Reply.Note != nil || page.Items[0].Reply.Deleted {
		t.Errorf("got %s", asText(page.Items[0].Reply))
	}
}

func TestMastodonThreads(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	var chain []string
	for i := range 13 {
		s := status{By: "bob", HTML: fmt.Sprint(i)}
		if i > 0 {
			s.ReplyTo = chain[i-1]
		}
		chain = append(chain, f.mastodon.AddStatuses(s)...)
	}
	top := chain[11]
	var direct []string
	for range 24 {
		direct = append(direct, f.mastodon.AddStatuses(status{By: "eve", HTML: "r", ReplyTo: top})...)
	}
	for range 4 {
		f.mastodon.AddStatuses(status{By: "ali", HTML: "n", ReplyTo: direct[0]})
	}
	hidden := f.mastodon.AddStatuses(status{By: "eve", HTML: "p", ReplyTo: top, OnlyFor: "eve"})[0]
	orphan := f.mastodon.AddStatuses(status{By: "bob", HTML: "o", ReplyTo: hidden})[0]
	// The server does not know of all replies to a post elsewhere.
	f.mastodon.Calls()

	thread := f.thread(top, "")
	f.wantCalls("a thread", "/api/v1/statuses/"+top, "/api/v1/statuses/"+top+"/context")
	wantShown(t, "above", thread.Ancestors, chain[1:11]...)
	if r := thread.Ancestors[0].Reply; r.ID != chain[0] || r.Deleted {
		t.Errorf("what is farther away: got %s", asText(r))
	}
	page := thread.Replies
	if len(page.Items) != 20 || page.Items[0].Note.ID != chain[12] || *page.Next != direct[18] {
		t.Fatalf("got %d replies, next %v", len(page.Items), *page.Next)
	}
	if n := page.Items[1]; n.Replies == nil || len(n.Replies.Items) != 3 || n.Replies.Next == nil || n.Replies.Items[0].Replies == nil {
		t.Errorf("the replies to a reply: got %s", asText(n))
	}
	rest, err := f.ReadReplies(t.Context(), f.owner, f.c.ID, top, *page.Next)
	must(t, err)
	var got []string
	for _, r := range rest.Items {
		got = append(got, r.Note.ID)
	}
	// A reply to what the account may not see is not lost.
	if want := append(slices.Clone(direct[19:]), orphan); !slices.Equal(got, want) || rest.Next != "" {
		t.Errorf("the others: got %v, want %v", got, want)
	}
	again := f.thread(top, *page.Next)
	if len(again.Replies.Items) != len(got) {
		t.Errorf("got %d", len(again.Replies.Items))
	}

	f.mastodon.SetTooLong(true)
	if long := f.thread(top, ""); !long.TooLong || long.Note.ID != top || len(long.Replies.Items) > 0 {
		t.Errorf("too long: got %s", asText(long))
	}
	_, err = f.ReadThread(t.Context(), f.owner, f.c.ID, hidden, "")
	wantError(t, "a post for others", err, misskey.ErrNotFound)
}

func TestMastodonProfiles(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.Service = f.process(service.WithCache(redistest.New(t), quiet()))
	ctx := t.Context()
	f.mastodon.AddUsers(
		mastodontest.FakeUser{Acct: "Bob", Followers: []string{"ali", "eve@far.example"}, More: map[string]any{
			"display_name": "Bob", "note": "<p>Hi <a href=\"https://x.example\">x.example</a></p>", "statuses_count": 7, "followers_count": 2, "locked": true,
			"fields": []any{map[string]any{"name": "**Web**", "value": `<a href="https://b.example/">b.example</a>`, "verified_at": "2026-12-01T00:00:00.000Z"}},
		}, Relation: map[string]any{"following": true, "requested_by": true}},
		mastodontest.FakeUser{Acct: "shy", EmptyLists: true, More: map[string]any{"hide_collections": true, "followers_count": 0}},
		mastodontest.FakeUser{Acct: "alone"},
		mastodontest.FakeUser{Acct: "new@far.example", Unknown: true},
		mastodontest.FakeUser{Acct: "new@пример.example", ASCII: "new@xn--e1afmkfd.example", Unknown: true},
	)
	read := func(name string) (api.Profile, error) {
		parsed, err := service.ParseUserName(name, f.c.Host)
		must(t, err)
		p, err := f.ReadProfile(ctx, f.owner, f.c.ID, parsed)
		return api.NewProfile(p), err
	}
	bob, err := read("bob")
	must(t, err)
	f.wantCalls("a profile", "/api/v1/accounts/lookup", "/api/v1/accounts/relationships", "/api/v2/instance")
	if bob.Acct != "Bob" || bob.Address != "Bob@accounts.example" || bob.Description != "Hi https://x.example" || len(bob.Content) != 1 || bob.NotesCount != 7 ||
		!bob.Locked || !bob.Relation.Following || !bob.Relation.Requests || bob.CreatedAt == nil {
		t.Errorf("got %s", asText(bob))
	}
	if field := bob.Fields[0]; field.Name != "**Web**" || field.Value != "https://b.example/" || len(*field.Content) != 1 || field.VerifiedAt == nil {
		t.Errorf("the field: got %s", asText(field))
	}
	// Again from the cache, with all that is in no answer of Misskey.
	again, err := read("bob")
	must(t, err)
	if asText(again) != asText(bob) {
		t.Errorf("from the cache: got %s", asText(again))
	}
	f.wantCalls("the profile again")
	if self, err := read("ali"); err != nil || !self.Self || self.Relation != nil {
		t.Errorf("the account itself: got %s, %v", asText(self), err)
	}
	if far, err := read("new@far.example"); err != nil || far.Acct != "new@far.example" || far.Address != "" || far.CreatedAt != nil {
		t.Errorf("a user whom the server did not know: got %s, %v", asText(far), err)
	}
	if far, err := read("new@пример.example"); err != nil || far.Acct != "new@xn--e1afmkfd.example" {
		t.Errorf("a host in Unicode: got %s, %v", asText(far), err)
	}
	_, err = read("nobody@far.example")
	wantError(t, "nobody elsewhere", err, service.ErrUserUnresolved)
	_, err = read("nobody")
	wantError(t, "nobody here", err, misskey.ErrNotFound)

	list := func(name string, limit int, after string) (api.Page[api.ListedUser], error) {
		page, err := f.ReadFollows(ctx, f.owner, f.c.ID, service.UserRef{Name: service.UserName{Username: name}}, service.ListFollowers, service.PageRequest{Limit: limit, After: after})
		return api.NewPage(page, api.NewListedUser), err
	}
	one, err := list("bob", 1, "")
	if err != nil || len(one.Items) != 1 || one.Items[0].User.Username != "ali" || one.Items[0].Relation != nil || one.Next == nil {
		t.Fatalf("got %s, %v", asText(one), err)
	}
	two, err := list("bob", 1, *one.Next)
	if err != nil || len(two.Items) != 1 || two.Items[0].User.Host != "far.example" || two.Items[0].Relation == nil || two.Next != nil {
		t.Errorf("got %s, %v", asText(two), err)
	}
	_, err = list("shy", 0, "")
	wantError(t, "a hidden list", err, service.ErrListHidden)
	if shy, err := read("shy"); err != nil || shy.FollowersCount != nil {
		t.Errorf("a hidden number: got %s, %v", asText(shy), err)
	}
	if none, err := list("alone", 0, ""); err != nil || len(none.Items) != 0 {
		t.Errorf("an empty list: got %s, %v", asText(none), err)
	}

	// More than Mastodon gives at once.
	many := make([]string, 90)
	for i := range many {
		many[i] = fmt.Sprintf("u%d", i)
	}
	f.mastodon.AddUsers(mastodontest.FakeUser{Acct: "famous", Followers: many})
	if page, err := list("famous", 100, ""); err != nil || len(page.Items) != 80 || page.Next == nil {
		t.Errorf("got %d users, %v", len(page.Items), err)
	}
}

func TestMastodonUserPosts(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	first := f.mastodon.AddStatuses(status{By: "bob", HTML: "a"}, status{By: "eve", HTML: "b"})
	more := f.mastodon.AddStatuses(status{By: "bob", HTML: "to myself", ReplyTo: first[0]}, status{By: "bob", HTML: "to eve", ReplyTo: first[1]})
	// What it replies to cannot be read.
	f.mastodon.Fail("/api/v1/statuses", 500)
	bob := service.UserRef{Name: service.UserName{Username: "bob"}}
	for withReplies, want := range map[bool][]string{false: {more[0], first[0]}, true: {more[1], more[0], first[0]}} {
		page, err := f.ReadUserNotes(t.Context(), f.owner, f.c.ID, bob, withReplies, service.NotesRequest{})
		must(t, err)
		wantShown(t, fmt.Sprint("with replies ", withReplies), api.NewNotePage(page).Items, want...)
	}
}

// A server can say anything.
func TestMastodonServersThatLie(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	good := f.mastodon.AddStatuses(status{By: "bob", HTML: "good"})[0]
	for _, acct := range []string{"a b", "../x", "x@", "x@y/z", "x@far.example/../y", "@", "x@@y", "<b>"} {
		f.mastodon.AddStatuses(status{By: "bob", HTML: "bad", More: map[string]any{
			"account": map[string]any{"id": "5", "username": "bob", "acct": acct},
		}})
	}
	f.mastodon.AddStatuses(status{By: "bob", HTML: "bad", More: map[string]any{"id": "../../x"}})
	page := f.timeline(service.TimelineHome, service.NotesRequest{})
	wantShown(t, "home", page.Items, good)

	// The host of the account's server is that of its pages. Whoever has it is
	// one of its own users, and nobody else is.
	f.mastodon.AddStatuses(
		status{By: "bob", HTML: "x", More: map[string]any{"account": map[string]any{"id": "6", "username": "ali", "acct": "ali@accounts.example"}}},
		status{By: "bob", HTML: "x", More: map[string]any{"account": map[string]any{"id": "7", "username": "ali", "acct": "ALI@" + f.c.Host}}},
	)
	page = f.timeline(service.TimelineHome, service.NotesRequest{})
	if a, b := page.Items[0].Author, page.Items[1].Author; a.Host != "" || b.Host != "accounts.example" {
		t.Errorf("got %+v and %+v", a, b)
	}

	negative := f.mastodon.AddStatuses(status{By: "bob", HTML: "x", More: map[string]any{
		"replies_count": -1, "reblogs_count": -5, "favourites_count": -3,
		"poll": map[string]any{"id": "1", "voters_count": -2, "options": []any{map[string]any{"title": "a", "votes_count": -4}}},
	}})[0]
	n := f.thread(negative, "").Note
	if n.RepliesCount != 0 || n.RenotesCount != 0 || len(n.Reactions) != 0 || *n.Poll.Voters != 0 || n.Poll.Choices[0].Votes != 0 {
		t.Errorf("got %s", asText(n))
	}

	// A thread in which posts reply to each other in a circle.
	f.mastodon.AddStatuses(status{ID: "900", By: "bob", HTML: "x", ReplyTo: "902"}, status{ID: "901", By: "bob", HTML: "y", ReplyTo: good, More: map[string]any{"in_reply_to_id": "901"}})
	f.thread(good, "")

	// The token does not get out, wherever it stands.
	for _, more := range []map[string]any{
		{"content": "<p>tok" + f.token + "</p>"}, {"content": "<p>" + f.token[:9] + "<b></b>" + f.token[9:] + "</p>"},
		{"spoiler_text": f.token}, {"filtered": mastodontest.Filtered(f.token, "warn", "home", "thread")},
	} {
		id := f.mastodon.AddStatuses(status{By: "bob", HTML: "x", More: more})[0]
		_, err := f.ReadThread(t.Context(), f.owner, f.c.ID, id, "")
		wantError(t, "a repeated token", err, misskey.ErrNotMisskey)
	}
}

func TestMastodonFailures(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	for status, want := range map[int]error{500: misskey.ErrUnavailable, 429: misskey.ErrRateLimited, 403: misskey.ErrRefused} {
		f.mastodon.Fail("/api/v1/timelines/home", status)
		_, err := f.ReadTimeline(t.Context(), f.owner, f.c.ID, service.TimelineHome, service.NotesRequest{})
		wantError(t, fmt.Sprint(status), err, want)
	}
	f.mastodon.Fail("/api/v1/timelines/home", 0)
	f.mastodon.Revoke(f.token)
	_, err := f.ReadTimeline(t.Context(), f.owner, f.c.ID, service.TimelineHome, service.NotesRequest{})
	wantError(t, "a revoked token", err, misskey.ErrKeyRefused)
	c, err := f.GetConnection(t.Context(), f.owner, f.c.ID)
	if err != nil || c.State != service.StateInvalid {
		t.Errorf("got %v, %v", c.State, err)
	}
}

// Whatever mikao cannot do yet is refused before the server hears of it.
func TestMastodonOnlyReads(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	ctx, as, id := t.Context(), f.owner, f.c.ID
	note := f.mastodon.AddStatuses(status{By: "bob", HTML: "x"})[0]
	bob := service.UserRef{Name: service.UserName{Username: "bob"}}
	post := service.Post{Text: "x", Visibility: misskey.VisibilityPublic}
	scheduled := service.ScheduledContent{Post: post}
	some := f.c.ID // of a scheduled post
	key := strings.Repeat("k", 32)
	one := func(_ any, err error) error { return err }
	for what, do := range map[string]func() error{
		"post":      func() error { return one(f.Post(ctx, as, id, key, post)) },
		"renote":    func() error { return one(f.Renote(ctx, as, id, key, note, "")) },
		"take back": func() error { return f.TakeBackRenote(ctx, as, id, note) },
		"delete":    func() error { return f.DeleteNote(ctx, as, id, note) },
		"react":     func() error { return one(f.React(ctx, as, id, note, "\u2764")) },
		"unreact":   func() error { return one(f.Unreact(ctx, as, id, note)) },
		"vote":      func() error { return one(f.Vote(ctx, as, id, note, 0)) },
		"upload": func() error {
			return one(f.UploadFile(ctx, as, id, service.NewFile{Name: "a", Size: 1, Content: strings.NewReader("a")}))
		},
		"describe":       func() error { return one(f.DescribeFile(ctx, as, id, "1", "x", false)) },
		"composer":       func() error { return one(f.ReadComposer(ctx, as, id, "", "")) },
		"composer reply": func() error { return one(f.ReadComposer(ctx, as, id, note, "")) },
		"recipient":      func() error { return one(f.FindRecipient(ctx, as, id, "@bob")) },
		"emoji":          func() error { return one(f.ListEmojis(ctx, as, id)) },
		"follow":         func() error { return one(f.Follow(ctx, as, id, bob)) },
		"unfollow":       func() error { return one(f.Unfollow(ctx, as, id, bob)) },
		"cancel":         func() error { return one(f.CancelFollowRequest(ctx, as, id, bob)) },
		"requests":       func() error { return one(f.ReadFollowRequests(ctx, as, id, service.PageRequest{})) },
		"accept":         func() error { return f.AcceptFollowRequest(ctx, as, id, bob) },
		"reject":         func() error { return f.RejectFollowRequest(ctx, as, id, bob) },
		"notifications":  func() error { return one(f.ReadNotifications(ctx, as, id, service.NotificationsRequest{})) },
		"mark":           func() error { return one(f.MarkNotificationsRead(ctx, as, id, nil)) },
		"stream":         func() error { return one(f.OpenStream(ctx, as, id, service.ActionConnectionReadTimeline, nil)) },
		"follow a timeline": func() error {
			return f.FollowTimeline(ctx, as, id, service.TimelineHome, "", func(service.Followed[misskey.Note]) error { return nil })
		},
		"follow notifications": func() error {
			return f.FollowNotifications(ctx, as, id, func(service.Followed[service.NotificationGroup]) error { return nil })
		},
		"schedule":           func() error { return one(f.Schedule(ctx, as, id, key, time.Now().Add(time.Hour), scheduled)) },
		"list scheduled":     func() error { return one(f.ListScheduled(ctx, as, id)) },
		"get scheduled":      func() error { return one(f.GetScheduled(ctx, as, id, some)) },
		"edit scheduled":     func() error { return one(f.EditScheduled(ctx, as, id, some, 1, time.Now().Add(time.Hour), scheduled)) },
		"cancel scheduled":   func() error { return one(f.CancelScheduled(ctx, as, id, some, 1)) },
		"retry scheduled":    func() error { return one(f.RetryScheduled(ctx, as, id, some, 1)) },
		"resolve scheduled":  func() error { return one(f.ResolveScheduled(ctx, as, id, some, 1, true)) },
		"scheduled composer": func() error { _, _, _, err := f.ReadScheduledComposer(ctx, as, id, some); return err },
	} {
		wantError(t, what, do(), service.ErrNotSupported)
	}
	counts, err := f.CountUnread(ctx, as)
	if err != nil || len(counts) != 0 {
		t.Errorf("unread: got %+v, %v", counts, err)
	}
	f.wantCalls("all that")
	if n := f.count("submissions") + f.count("scheduled_posts"); n != 0 {
		t.Errorf("%d rows are left", n)
	}
}

// What a Misskey server sends under the names that mikao uses for others does
// not pass for them.
func TestMisskeyCannotSendWhatIsForOthers(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	extra := map[string]any{"extra": map[string]any{"Content": []any{map[string]any{"kind": "link", "url": "javascript:alert(1)"}}, "LeftOut": true, "Filters": []string{"x"}}}
	id := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "x", More: extra})[0]
	thread, err := f.ReadThread(t.Context(), service.AsUser(alice.ID), c.ID, id, "")
	must(t, err)
	n := api.NewNote(thread.Note)
	if n.Text != "x" || n.Content != nil || n.Filtered != nil {
		t.Errorf("got %s", asText(n))
	}
}
