//go:build misskey

package service_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/service"
)

func (m *onMisskey) mustPost(c service.Connection, p service.Post) misskey.Note {
	m.t.Helper()
	posted, err := m.Post(m.t.Context(), m.actor, c.ID, service.NewSubmissionKey(), p)
	must(m.t, err)
	if posted.Note == nil {
		m.t.Fatalf("the server did not describe the note %s", posted.ID)
	}
	return *posted.Note
}

func TestMisskeyPost(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		bob := m.in.NewAccount(t)

		var picture bytes.Buffer
		must(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))))
		file, err := m.UploadFile(t.Context(), m.actor, c.ID, service.NewFile{
			Name: "a/b..png", Size: int64(picture.Len()), Content: &picture,
		})
		must(t, err)
		file, err = m.DescribeFile(t.Context(), m.actor, c.ID, file.ID, "A sun", true)
		must(t, err)
		if file.Name != "a_b.png" || file.Comment != "A sun" || !file.Sensitive || file.Type != "image/png" {
			t.Errorf("got %+v", file)
		}
		recipient, err := m.FindRecipient(t.Context(), m.actor, c.ID, "@"+bob.Username+"@"+m.host)
		must(t, err)
		key := service.NewSubmissionKey()
		post := service.Post{
			Text: "hello", CW: "careful", Visibility: misskey.VisibilitySpecified, RecipientIDs: []string{recipient.ID}, LocalOnly: true,
			FileIDs: []string{file.ID}, Poll: &service.PostPoll{Choices: []string{"a", "b"}, OpenFor: 3600},
		}
		stays := m.in.TakesWithNotes(t, "localOnly")
		if !stays {
			_, err := m.Post(t.Context(), m.actor, c.ID, key, post)
			wantError(t, "a note that is to stay", err, service.ErrLocalNotesLeave)
			post.LocalOnly = false
		}
		posted, err := m.Post(t.Context(), m.actor, c.ID, key, post)
		must(t, err)
		if posted.Warning != "" {
			t.Errorf("the server did otherwise: %s", posted.Warning)
		}
		got := api.NewNote(*posted.Note)
		if got.Text != "hello" || *got.CW != "careful" || got.Visibility != misskey.VisibilitySpecified || got.LocalOnly != stays ||
			len(got.Files) != 1 || got.Files[0].Description != "A sun" || got.Poll == nil || got.Poll.ExpiresAt == nil {
			t.Errorf("got %+v", got)
		}
		again, err := m.Post(t.Context(), m.actor, c.ID, key, post)
		must(t, err)
		if again.ID != posted.ID || again.Note == nil {
			t.Errorf("got %+v, want the same note", again)
		}
		var theirs struct{ Text *string }
		must(t, m.in.Call(t.Context(), bob.Token, "notes/show", map[string]string{"noteId": posted.ID}, &theirs))
		if theirs.Text == nil || *theirs.Text != "hello" {
			t.Errorf("the recipient sees %+v", theirs)
		}

		post = public("x")
		post.FileIDs = []string{"0"}
		_, err = m.Post(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), post)
		wantError(t, "missing file", err, service.ErrFileGone)
		_, err = m.FindRecipient(t.Context(), m.actor, c.ID, "@nobody_of_this_name")
		wantError(t, "nobody", err, misskey.ErrNotFound)

		composer, err := m.ReadComposer(t.Context(), m.actor, c.ID, "", "")
		must(t, err)
		if (composer.LocalNotes == service.LocalNotesKept) != stays || composer.LocalNotes == service.LocalNotesUnsure {
			t.Errorf("got %s, want that notes stay: %v", composer.LocalNotes, stays)
		}
		if composer.TextLimit < 1000 || composer.FileLimit < 1<<20 {
			t.Errorf("got the limits %+v", composer)
		}
		_, err = m.ListEmojis(t.Context(), m.actor, c.ID)
		must(t, err)
	})
}

// If the answer is lost after the server has made a note, nothing asks for
// that note again.
func TestMisskeyLostAnswer(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		lossy, asked := startLossyProxy(t, m.in.URL, "/api/notes/create")
		m.guard, err = netguard.New(m.host + "," + strings.TrimPrefix(lossy, "http://"))
		must(t, err)
		m.restart(m.guard, m.keyFile)
		m.exec("UPDATE connections SET origin = $1", lossy)

		key := service.NewSubmissionKey()
		for range 3 {
			_, err = m.Post(t.Context(), m.actor, c.ID, key, public("once"))
			wantError(t, "without an answer", err, misskey.ErrOutcomeUnknown)
		}
		if n := asked.Load(); n != 1 {
			t.Errorf("the server was asked %d times", n)
		}
		notes := func() (n int) {
			var list []struct{ Text string }
			must(t, m.in.Call(t.Context(), m.account.Token, "users/notes", map[string]string{"userId": m.account.ID}, &list))
			return len(list)
		}
		eventually(t, "the note is there", func() bool { return notes() > 0 })
		if n := notes(); n != 1 {
			t.Errorf("there are %d notes", n)
		}
	})
}

// startLossyProxy passes everything on to a server, and loses its answers
// to one endpoint. It returns its own address, and how many it has lost.
func startLossyProxy(t *testing.T, server, path string) (string, *atomic.Int32) {
	t.Helper()
	to, err := url.Parse(server)
	must(t, err)
	lost := new(atomic.Int32)
	proxy := httputil.NewSingleHostReverseProxy(to)
	proxy.ModifyResponse = func(res *http.Response) error {
		if res.Request.URL.Path == path {
			lost.Add(1)
			return errors.New("lost")
		}
		return nil
	}
	proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) }
	srv := httptest.NewServer(proxy)
	t.Cleanup(srv.Close)
	return srv.URL, lost
}

// Replies and quotes keep to the audience of the other note, and direct
// ones reach everybody who takes part.
func TestMisskeyReplyAndQuote(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		bob, eve := m.in.NewAccount(t), m.in.NewAccount(t)
		theirs := func(params map[string]any) string {
			t.Helper()
			var created struct {
				CreatedNote struct{ ID string }
			}
			must(t, m.in.Call(t.Context(), bob.Token, "notes/create", params, &created))
			return created.CreatedNote.ID
		}
		home := theirs(map[string]any{"text": "at home", "visibility": "home"})
		reply := public("too wide")
		reply.ReplyID = home
		_, err = m.Post(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), reply)
		wantInputError(t, "wider", err, "visibility", "wider")
		reply.Visibility = misskey.VisibilityHome
		if got := m.mustPost(c, reply); got.ReplyID != home || got.Visibility != misskey.VisibilityHome {
			t.Errorf("got %+v", got)
		}
		quote := service.Post{Text: "a quote", Visibility: misskey.VisibilityFollowers, QuoteID: home}
		if got := m.mustPost(c, quote); got.RenoteID != home || got.IsPureRenote() || got.Visibility != misskey.VisibilityFollowers {
			t.Errorf("got %+v", got)
		}

		// Servers differ in what they make of a public reply to a note for
		// followers. mikao asks for none.
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "following/create", map[string]string{"userId": bob.ID}, nil))
		private := service.Post{Text: "for followers", ReplyID: theirs(map[string]any{"text": "for followers", "visibility": "followers"})}
		for _, wider := range []misskey.Visibility{misskey.VisibilityPublic, misskey.VisibilityHome} {
			private.Visibility = wider
			_, err = m.Post(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), private)
			wantInputError(t, string(wider), err, "visibility", "wider")
		}
		private.Visibility = misskey.VisibilityFollowers
		if got := m.mustPost(c, private); got.ReplyID != private.ReplyID || got.Visibility != misskey.VisibilityFollowers {
			t.Errorf("got %+v", got)
		}

		direct := theirs(map[string]any{
			"text": "direct", "visibility": "specified", "visibleUserIds": []string{m.account.ID, eve.ID},
		})
		composer, err := m.ReadComposer(t.Context(), m.actor, c.ID, direct, "")
		must(t, err)
		names := recipientNames(composer)
		if want := []string{bob.Username, eve.Username}; !slices.Equal(names, want) || composer.Target.Omitted != 0 {
			t.Errorf("got the recipients %v, want %v", names, want)
		}
		answer := service.Post{Text: "an answer", Visibility: misskey.VisibilitySpecified, ReplyID: direct}
		for _, u := range composer.Target.Recipients {
			answer.RecipientIDs = append(answer.RecipientIDs, u.ID)
		}
		made := m.mustPost(c, answer)
		for _, reader := range []misskeytest.Account{bob, eve} {
			var seen struct{ Text *string }
			must(t, m.in.Call(t.Context(), reader.Token, "notes/show", map[string]string{"noteId": made.ID}, &seen))
			if seen.Text == nil {
				t.Errorf("%s does not see the answer", reader.Username)
			}
		}
		_, err = m.Renote(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), direct, "")
		wantError(t, "renote of a direct note", err, service.ErrNotToPassOn)
	})
}

// Misskey publishes whatever is posted into a channel. mikao must not let
// that happen to a direct reply.
func TestMisskeyReplyInAChannel(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		var channel, created struct {
			ID          string
			CreatedNote struct{ ID string }
		}
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "channels/create", map[string]string{"name": "Cooking", "username": "cooking_" + strings.ToLower(rand.Text()[:10])}, &channel)) // Some servers give a channel a user name.
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "notes/create",
			map[string]string{"text": "in a channel", "channelId": channel.ID}, &created))
		id := created.CreatedNote.ID
		reply := service.Post{Text: "secret", Visibility: misskey.VisibilitySpecified, ReplyID: id}
		if !m.in.TakesWithNotes(t, "localOnly") {
			composer, err := m.ReadComposer(t.Context(), m.actor, c.ID, id, "")
			if err != nil || composer.Target.LocalOnly || len(composer.Target.Visibilities) != 4 {
				t.Errorf("got %+v, %v", composer, err)
			}
			for _, reply.Visibility = range composer.Target.Visibilities {
				got := m.mustPost(c, reply)
				if got.Channel != nil || got.Visibility != reply.Visibility || got.LocalOnly || got.ReplyID != id {
					t.Errorf("a reply that is %s: got %+v", reply.Visibility, got)
				}
			}
			return
		}
		_, err = m.Post(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), reply)
		wantInputError(t, "direct", err, "visibility", "channel")
		reply.Visibility = misskey.VisibilityPublic
		if got := m.mustPost(c, reply); got.Channel == nil || got.Channel.ID != channel.ID || !got.LocalOnly {
			t.Errorf("got %+v", got)
		}
		// This is what the refusal is for.
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "notes/create",
			map[string]any{"text": "x", "replyId": id, "visibility": "specified", "visibleUserIds": []string{}}, &created))
		thread, err := m.ReadThread(t.Context(), m.actor, c.ID, created.CreatedNote.ID, "")
		must(t, err)
		if got := thread.Note.Visibility; got != misskey.VisibilityPublic {
			t.Errorf("Misskey made a direct reply %q; the rule for channels may no longer be needed", got)
		}
	})
}

// eventuallyAllowed repeats what Misskey allows only so often. A refused
// call counts too, so it waits longer than any of these limits.
func eventuallyAllowed(t *testing.T, what string, do func() error) {
	t.Helper()
	eventually(t, what, func() bool {
		err := do()
		if errors.Is(err, misskey.ErrRateLimited) {
			time.Sleep(3500 * time.Millisecond)
			return false
		}
		must(t, err)
		return true
	})
}

func TestMisskeyRenoteAndDelete(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		note := m.mustPost(c, service.Post{Text: "original", Visibility: misskey.VisibilityHome})
		quote := m.mustPost(c, service.Post{Text: "quote", Visibility: misskey.VisibilityHome, QuoteID: note.ID})
		key := service.NewSubmissionKey()
		var renote service.Posted
		for range 2 {
			renote, err = m.Renote(t.Context(), m.actor, c.ID, key, note.ID, "")
			must(t, err)
		}
		if !renote.Note.IsPureRenote() || renote.Note.Visibility != misskey.VisibilityHome {
			t.Errorf("got %+v", renote.Note)
		}
		var renotes []struct{ ID, Text string }
		must(t, m.in.Call(t.Context(), m.account.Token, "notes/renotes", map[string]string{"noteId": note.ID}, &renotes))
		// Some servers leave out quotes here.
		renotes = slices.DeleteFunc(renotes, func(n struct{ ID, Text string }) bool { return n.ID == quote.ID })
		if len(renotes) != 1 {
			t.Errorf("got %+v, want one renote", renotes)
		}
		_, err = m.Renote(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), renote.ID, "")
		wantInputError(t, "renote of a renote", err, "note", note.ID)

		eventuallyAllowed(t, "taking back", func() error { return m.TakeBackRenote(t.Context(), m.actor, c.ID, renote.ID) })
		eventuallyAllowed(t, "deleting", func() error { return m.DeleteNote(t.Context(), m.actor, c.ID, note.ID) })
		wantError(t, "gone", m.DeleteNote(t.Context(), m.actor, c.ID, note.ID), misskey.ErrNotFound)
		// Some servers delete the quotes of a note with it.
		if _, err := m.ReadThread(t.Context(), m.actor, c.ID, quote.ID, ""); err != nil && !errors.Is(err, misskey.ErrNotFound) {
			t.Errorf("the quote: %v", err)
		}

		// The administrator could delete it.
		admin, err := m.Connect(t.Context(), m.actor, m.owner.ID, m.in.URL, config.NewSecret(m.in.NewToken(t, m.in.Admin, misskeytest.Permissions...)))
		must(t, err)
		other := m.mustPost(c, public("another one"))
		wantError(t, "somebody else's", m.DeleteNote(t.Context(), m.actor, admin.ID, other.ID), service.ErrNotOwnNote)
	})
}

// addEmoji gives the server a custom emoji and returns its name.
func (m *onMisskey) addEmoji(c service.Connection) string {
	m.t.Helper()
	var picture bytes.Buffer
	must(m.t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))))
	file, err := m.UploadFile(m.t.Context(), m.actor, c.ID, service.NewFile{
		Name: "e.png", Size: int64(picture.Len()), Content: &picture,
	})
	must(m.t, err)
	name := "r_" + strings.ToLower(file.ID)
	var emoji struct {
		ID string `json:"id"`
	}
	must(m.t, m.in.Call(m.t.Context(), m.in.Admin.NativeToken, "admin/emoji/add", map[string]any{"name": name, "fileId": file.ID}, &emoji))
	m.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		must(m.t, m.in.Call(ctx, m.in.Admin.NativeToken, "admin/emoji/delete", map[string]string{"id": emoji.ID}, nil))
	})
	return name
}

func TestMisskeyReactAndVote(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		post := public("?")
		post.Poll = &service.PostPoll{Choices: []string{"a", "b"}}
		note := m.mustPost(c, post)
		// At once, when Misskey does not tell one's own reaction yet. The
		// second time it is there already.
		for range 2 {
			now, err := m.React(t.Context(), m.actor, c.ID, note.ID, "👍")
			must(t, err)
			if now == nil || now.MyReaction != "👍" || now.Reactions["👍"] != 1 {
				t.Errorf("got %+v", now)
			}
		}
		now, err := m.React(t.Context(), m.actor, c.ID, note.ID, "❤️")
		must(t, err)
		if now.MyReaction != "\u2764" || len(now.Reactions) != 1 {
			t.Errorf("got %q of %v", now.MyReaction, now.Reactions)
		}
		// Another one in place of it, with one call. Whoever sees a custom one
		// of the server can use it, too.
		name := m.addEmoji(c)
		eventuallyAllowed(t, "a custom one", func() error {
			now, err = m.React(t.Context(), m.actor, c.ID, note.ID, ":"+name+":")
			return err
		})
		if got := api.NewNote(*now).Reactions; len(got) != 1 || got[0].Reaction != ":"+name+"@.:" || !got[0].Mine || !got[0].Usable {
			t.Errorf("got %+v", got)
		}
		eventuallyAllowed(t, "taking back", func() error {
			now, err = m.Unreact(t.Context(), m.actor, c.ID, note.ID)
			return err
		})
		if now.MyReaction != "" || len(now.Reactions) != 0 {
			t.Errorf("got %q of %v", now.MyReaction, now.Reactions)
		}
		eventuallyAllowed(t, "taking back nothing", func() error {
			_, err := m.Unreact(t.Context(), m.actor, c.ID, note.ID)
			return err
		})
		likes := m.post(map[string]any{"text": "likes only", "reactionAcceptance": "likeOnly"})
		now, err = m.React(t.Context(), m.actor, c.ID, likes, "👍")
		must(t, err)
		if now.MyReaction != "\u2764" || api.NewNote(*now).Accepts != api.AcceptsLikes {
			t.Errorf("got %+v", now)
		}

		now, err = m.Vote(t.Context(), m.actor, c.ID, note.ID, 1)
		must(t, err)
		if got := now.Poll.Choices[1]; got.Votes != 1 || !got.IsVoted {
			t.Errorf("got %+v", now.Poll)
		}
		_, err = m.Vote(t.Context(), m.actor, c.ID, note.ID, 0)
		wantError(t, "a second vote", err, service.ErrAlreadyVoted)
	})
}

// Misskey's own answer to a key without the permission.
func TestMisskeyWritingWithoutPermission(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.in.NewToken(t, m.account, "read:account"))
		must(t, err)
		_, err = m.Post(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), public("x"))
		wantError(t, "post", err, misskey.ErrPermissionMissing)
		data := bytes.Repeat([]byte("a"), 1<<20)
		_, err = m.UploadFile(t.Context(), m.actor, c.ID, service.NewFile{Size: int64(len(data)), Content: bytes.NewReader(data)})
		wantError(t, "upload", err, misskey.ErrPermissionMissing)
		var remote *misskey.Error
		if !errors.As(err, &remote) || remote.Status != http.StatusForbidden {
			t.Errorf("got %v", err)
		}
	})
}

// The page says of a name in a direct note that is not among the recipients
// that only a user of another server may get it.
func TestMisskeyNameInDirectNote(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		chosen, named := m.in.NewAccount(t), m.in.NewAccount(t)
		note := m.mustPost(c, service.Post{
			Text: "@" + chosen.Username + " what about @" + named.Username, Visibility: misskey.VisibilitySpecified, RecipientIDs: []string{chosen.ID},
		})
		for _, reader := range []struct {
			account misskeytest.Account
			reads   bool
		}{{chosen, true}, {named, false}} {
			var got struct {
				Text     *string `json:"text"`
				IsHidden bool    `json:"isHidden"`
			}
			err := m.in.Call(t.Context(), reader.account.Token, "notes/show", map[string]string{"noteId": note.ID}, &got)
			if reads := err == nil && !got.IsHidden && got.Text != nil && *got.Text != ""; reads != reader.reads {
				t.Errorf("@%s: got %+v, %v", reader.account.Username, got, err)
			}
		}
	})
}
