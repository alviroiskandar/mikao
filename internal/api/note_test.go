package api_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

func misskeyNote(id string) misskey.Note {
	text := "text of " + id
	return misskey.Note{
		ID: id, CreatedAt: at, Text: &text, Visibility: misskey.VisibilityPublic,
		User: misskey.User{ID: "u" + id, Username: "name" + id},
	}
}

func asJSON(t *testing.T, value any) string {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

const emptyNoteJSON = `"cw":null,"text":"","emojis":{},"files":[],"hasPoll":false,"poll":null,"reply":null,"renote":null,` +
	`"repliesCount":0,"renotesCount":0,"reactions":[],"accepts":"all"}`

func authorJSON(id string) string {
	return `"author":{"id":"u` + id + `","username":"name` + id + `","host":"","name":"","avatarUrl":"","isBot":false,"emojis":{}},`
}

// Scripts rely on this text.
func TestNoteJSON(t *testing.T) {
	t.Parallel()
	bare := misskey.Note{ID: "a", CreatedAt: at, User: misskey.User{ID: "ua", Username: "namea"}, Visibility: misskey.VisibilityHome}
	const start = `{"id":"a","createdAt":"2026-12-28T12:30:00Z",`
	want := start + authorJSON("a") + `"hidden":false,"visibility":"home","localOnly":false,"channel":"","url":"",` + emptyNoteJSON
	if got := asJSON(t, api.NewNote(bare)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	// Hidden notes have nothing of their content, whatever was sent.
	end, cw, text := at.Add(time.Hour), "", "hello"
	full := bare
	full.CW, full.Text, full.LocalOnly, full.URI = &cw, &text, true, "https://remote.example/n/1"
	full.Channel = &misskey.Channel{ID: "c", Name: "Cooking"}
	full.Emojis = map[string]string{"cat": "https://media.example/cat.png"}
	full.Files = []misskey.DriveFile{{ID: "f", Name: "a.png", Type: "image/png", Size: 5, URL: "https://media.example/a.png", Comment: "A sun", Sensitive: true}}
	full.Files[0].Properties.Width, full.Files[0].Properties.Height = 10.6, -1
	full.Poll = &misskey.Poll{Multiple: true, ExpiresAt: &end, Choices: []misskey.PollChoice{{Text: "yes", Votes: 2, IsVoted: true}}}
	full.Reactions = map[string]int{"👍": 2, ":cat@.:": 7, ":b@remote.example:": 2, "🎉": 0}
	full.ReactionEmojis = map[string]string{"cat@.": "https://media.example/cat.png", "b@remote.example": "https://media.example/b.png"}
	full.UsableEmojis = map[string]string{"b": "https://media.example/own.png"}
	full.MyReaction = ":cat@.:"
	full.RepliesCount, full.RenoteCount = 3, -1
	full.ReactionAcceptance = "nonSensitiveOnly"
	head := authorJSON("a") + `"hidden":false,"visibility":"home","localOnly":true,"channel":"Cooking","url":"https://remote.example/n/1","uri":"https://remote.example/n/1",`
	reactions := `"repliesCount":3,"renotesCount":0,"reactions":[` +
		`{"reaction":":cat@.:","url":"https://media.example/cat.png","count":7,"mine":true,"usable":false},` +
		`{"reaction":":b@remote.example:","url":"https://media.example/b.png","count":2,"mine":false,"usable":true,"ownUrl":"https://media.example/own.png"},` +
		`{"reaction":"👍","url":"","count":2,"mine":false,"usable":true}],"accepts":"nonSensitive"}`
	want = start + head + `"cw":"","text":"hello","emojis":{"cat":"https://media.example/cat.png"},` +
		`"files":[{"id":"f","name":"a.png","type":"image/png","size":5,"url":"https://media.example/a.png","thumbnailUrl":"",` +
		`"description":"A sun","sensitive":true,"width":11,"height":0}],` +
		`"hasPoll":true,"poll":{"multiple":true,"expiresAt":"2026-12-28T13:30:00Z","choices":[{"text":"yes","votes":2,"mine":true}]},` +
		`"reply":null,"renote":null,` + reactions
	if got := asJSON(t, api.NewNote(full)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	full.IsHidden = true
	want = start + strings.Replace(head, `"hidden":false`, `"hidden":true`, 1) +
		`"cw":null,"text":"","emojis":{"cat":"https://media.example/cat.png"},"files":[],"hasPoll":false,"poll":null,"reply":null,"renote":null,` + reactions
	if got := asJSON(t, api.NewNote(full)); got != want {
		t.Errorf("hidden: got  %s\nwant %s", got, want)
	}
}

// What moderators impose on a user shows wherever a note of the user does,
// along with the warning of the author.
func TestImposedWarnings(t *testing.T) {
	t.Parallel()
	own := "careful"
	n := misskeyNote("a")
	n.User.MandatoryCW = json.RawMessage(`"spoilers"`)
	with := n
	with.CW = &own
	outer := misskeyNote("b")
	outer.ReplyID, outer.Reply, outer.RenoteID, outer.Renote = "a", &n, "a", &with
	note := api.NewNote(outer)
	notification := api.NewNotification(service.NotificationGroup{Members: []misskey.Notification{{
		ID: "n", Type: misskey.NotificationReply, User: &n.User, Note: &with,
	}}})
	for what, c := range map[string]struct {
		got  *string
		want string
	}{
		"alone":           {api.NewNote(n).CW, "spoilers"},
		"both":            {api.NewNote(with).CW, "careful, spoilers"},
		"replied to":      {note.Reply.Note.CW, "spoilers"},
		"quoted":          {note.Renote.Note.CW, "careful, spoilers"},
		"in notification": {notification.Note.CW, "careful, spoilers"},
	} {
		if c.got == nil || *c.got != c.want {
			t.Errorf("%s: got %v, want %q", what, c.got, c.want)
		}
	}
	if note.CW != nil {
		t.Errorf("the note of another user has the warning %q", *note.CW)
	}
}

func TestUnknownVisibilityIsTheNarrowest(t *testing.T) {
	t.Parallel()
	n := misskeyNote("a")
	n.Visibility = "new"
	if got := api.NewNote(n).Visibility; got != misskey.VisibilitySpecified {
		t.Errorf("got %q", got)
	}
}

func TestAcceptedReactions(t *testing.T) {
	t.Parallel()
	for acceptance, want := range map[string]api.Accepts{
		"": api.AcceptsAll, "likeOnly": api.AcceptsLikes, "nonSensitiveOnly": api.AcceptsNonSensitive,
		// These differ only for users of other servers.
		"likeOnlyForRemote": api.AcceptsAll, "nonSensitiveOnlyForLocalLikeOnlyForRemote": api.AcceptsNonSensitive,
	} {
		n := misskeyNote("a")
		n.ReactionAcceptance = acceptance
		if got := api.NewNote(n).Accepts; got != want {
			t.Errorf("%q: got %q", acceptance, got)
		}
	}
}

// describeRef says what a reference holds: "a" for a note, "a deleted" or
// "a unread".
func describeRef(ref *api.NoteRef) string {
	switch {
	case ref == nil:
		return "none"
	case ref.Deleted:
		return ref.ID + " deleted"
	case ref.Note == nil:
		return ref.ID + " unread"
	}
	return ref.Note.ID
}

func TestNoteReferences(t *testing.T) {
	t.Parallel()
	with := func(n misskey.Note, reply, renote string) *misskey.Note {
		n.ReplyID, n.RenoteID = reply, renote
		return &n
	}
	want := func(what string, ref *api.NoteRef, want string) {
		t.Helper()
		if got := describeRef(ref); got != want {
			t.Errorf("%s: got %s, want %s", what, got, want)
		}
	}
	gone := api.NewNote(*with(misskeyNote("a"), "r", "q"))
	want("reply", gone.Reply, "r deleted")
	want("renote", gone.Renote, "q deleted")

	// Misskey sends what is in a reply without its references.
	n := with(misskeyNote("a"), "b", "c")
	n.Reply = with(misskeyNote("b"), "r", "q")
	n.Renote = with(misskeyNote("c"), "r", "d")
	n.Renote.Renote = with(misskeyNote("d"), "r", "e")
	n.Renote.Renote.Renote = with(misskeyNote("e"), "r", "f")
	got := api.NewNote(*n)
	want("of the reply", got.Reply.Note.Reply, "r unread")
	want("of the reply", got.Reply.Note.Renote, "q unread")
	want("of the original", got.Renote.Note.Reply, "r deleted")
	want("of the original's original", got.Renote.Note.Renote.Note.Reply, "r deleted")
	want("of the third original", got.Renote.Note.Renote.Note.Renote.Note.Reply, "r unread")

	// However deep a server nests them, there is an end.
	deep := misskeyNote("x")
	for range 1000 {
		inner := deep
		deep = *with(misskeyNote("x"), "", "x")
		deep.Renote = &inner
	}
	if text := asJSON(t, api.NewNote(deep)); strings.Count(text, `"author"`) > 6 {
		t.Errorf("%d notes in a note", strings.Count(text, `"author"`))
	}
}

func TestNoteLists(t *testing.T) {
	t.Parallel()
	if got := asJSON(t, api.NewNotePage(service.NotePage{})); got != `{"items":[],"next":null,"newer":null}` {
		t.Errorf("got %s", got)
	}
	page := api.NewNotePage(service.NotePage{Notes: []misskey.Note{misskeyNote("a")}, Older: "o", Newer: "n"})
	if len(page.Items) != 1 || *page.Next != "o" || *page.Newer != "n" {
		t.Errorf("got %+v", page)
	}
	thread := api.NewThread(service.Thread{
		Note: misskeyNote("a"),
		Replies: service.Replies{Next: "z", Items: []service.Reply{
			{Note: misskeyNote("b"), Replies: &service.Replies{}},
			{Note: misskeyNote("c")},
		}},
	})
	got := asJSON(t, thread)
	for _, want := range []string{
		`"ancestors":[]`, `"replies":{"items":[],"next":null}}`, `"replies":null}],"next":"z"}}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s without %s", got, want)
		}
	}
}
