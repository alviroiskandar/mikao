//go:build misskey

package misskey

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
)

// account is an account of its own for a test, and a client using it.
type account struct {
	*Client
	misskeytest.Account
	in *misskeytest.Instance
}

func newAccount(t *testing.T, in *misskeytest.Instance) account {
	t.Helper()
	a := in.NewAccount(t)
	return account{instanceClient(t, in, a.Token), a, in}
}

func instanceClient(t *testing.T, in *misskeytest.Instance, token string) *Client {
	t.Helper()
	guard, err := netguard.New(strings.TrimPrefix(in.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse(in.URL)
	if err != nil {
		t.Fatal(err)
	}
	return New(guard, origin, NewKey(token))
}

func (a account) post(t *testing.T, n NewNote) Note {
	t.Helper()
	if n.Visibility == "" {
		n.Visibility = VisibilityPublic
	}
	return must(a.CreateNote(t.Context(), n))(t)
}

// must fails the test unless a call succeeded.
func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// eventually waits for what Misskey does after it has answered.
func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !done(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

func ids(p Page[Note]) []string {
	list := make([]string, 0, len(p.Items))
	for _, n := range p.Items {
		list = append(list, n.ID)
	}
	return list
}

func wantIDs(t *testing.T, what string, p Page[Note], want ...string) {
	t.Helper()
	if got := ids(p); !slices.Equal(got, want) || p.Dropped != 0 {
		t.Errorf("%s: got %v and %d dropped, want %v", what, got, p.Dropped, want)
	}
}

func wantCode(t *testing.T, err, kind error, code string) {
	t.Helper()
	checkError(t, err, kind)
	if e := details(t, err); e.Code != code {
		t.Errorf("got %v, want the code %s", err, code)
	}
}

func pngFile(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMisskeyServer(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		anonymous := instanceClient(t, in, "")
		m := must(anonymous.Meta(t.Context()))(t)
		if m.Version != in.Version || m.URI != in.URL || m.MaxNoteTextLength == 0 || m.MaxFileSize == 0 {
			t.Errorf("got %+v", m)
		}

		// Only an administrator can add an emoji.
		admin := instanceClient(t, in, in.Admin.NativeToken)
		file := must(admin.Upload(t.Context(), NewFile{Name: "e.png", Content: bytes.NewReader(pngFile(t))}))(t)
		name := "t_" + strings.ToLower(file.ID)
		var emoji struct {
			ID string `json:"id"`
		}
		check(t, in.Call(t.Context(), in.Admin.NativeToken, "admin/emoji/add",
			map[string]any{"name": name, "fileId": file.ID, "aliases": []string{"other"}, "isSensitive": true}, &emoji))
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			emojiErr := in.Call(ctx, in.Admin.NativeToken, "admin/emoji/delete", map[string]string{"id": emoji.ID}, nil)
			err := in.Call(ctx, in.Admin.NativeToken, "drive/files/delete", map[string]string{"fileId": file.ID}, nil)
			if misskeytest.ErrorCode(err) == "NO_SUCH_FILE" {
				err = nil // Some servers delete it with the emoji.
			}
			if err := errors.Join(emojiErr, err); err != nil {
				t.Error(err)
			}
		})
		var e Emoji
		dropped := must(anonymous.Emojis(t.Context(), func(each Emoji) {
			if each.Name == name {
				e = each
			}
		}))(t)
		if dropped != 0 {
			t.Errorf("%d emoji were not understood", dropped)
		}
		if e.URL == "" || !slices.Equal(e.Aliases, []string{"other"}) || !e.Sensitive || e.LocalOnly || e.Category != "" {
			t.Errorf("got %+v", e)
		}

		a := newAccount(t, in)
		n := a.post(t, NewNote{Text: "custom"})
		check(t, a.React(t.Context(), n.ID, ":"+name+":"))
		if n = must(a.Note(t.Context(), n.ID))(t); n.Reactions[":"+name+"@.:"] != 1 {
			t.Errorf("got reactions %v", n.Reactions)
		}
	})
}

func TestMisskeyMe(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		a := newAccount(t, in)
		me := must(a.Me(t.Context()))(t)
		if me.ID != a.ID || me.Username != a.Username || me.Host != "" || me.IsFollowing != nil || me.CreatedAt.IsZero() ||
			!me.Policies.LocalTimeline || !me.Policies.GlobalTimeline || !me.Policies.PublicNotes {
			t.Errorf("got %+v", me)
		}
	})
}

func TestMisskeyTimelines(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a, b := newAccount(t, in), newAccount(t, in)
		check(t, a.Follow(ctx, b.ID))
		followed := b.post(t, NewNote{Text: "for followers", Visibility: VisibilityFollowers})
		public := a.post(t, NewNote{Text: "for all"})
		for name, c := range map[string]struct {
			get           func(context.Context, Paging) (Page[Note], error)
			followersOnly bool
		}{
			"home":   {a.HomeTimeline, true},
			"local":  {a.LocalTimeline, false},
			"social": {a.SocialTimeline, true},
			"global": {a.GlobalTimeline, false},
		} {
			// Notes reach timelines after the answer. Other tests post at
			// the same time.
			eventually(t, name+" timeline", func() bool {
				p := must(c.get(ctx, Paging{SinceID: followed.ID, Limit: 100}))(t)
				return slices.Contains(ids(p), public.ID)
			})
			p := must(c.get(ctx, Paging{UntilID: public.ID, Limit: 100}))(t)
			if got := slices.Contains(ids(p), followed.ID); got != c.followersOnly {
				t.Errorf("%s timeline: got the note for followers: %v", name, got)
			}
			if p.Dropped != 0 {
				t.Errorf("%s timeline: %d dropped", name, p.Dropped)
			}
		}
	})
}

func TestMisskeyPaging(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		var n [4]string
		for i := range n {
			n[i] = a.post(t, NewNote{Text: "note " + strconv.Itoa(i)}).ID
		}
		reply := a.post(t, NewNote{Text: "reply", ReplyID: must(newAccount(t, in).CreateNote(ctx, NewNote{Text: "x", Visibility: VisibilityHome}))(t).ID})
		eventually(t, "the notes of the user", func() bool {
			return len(must(a.UserNotes(ctx, a.ID, true, Paging{}))(t).Items) == 5
		})
		get := func(p Paging) Page[Note] { t.Helper(); return must(a.UserNotes(ctx, a.ID, false, p))(t) }

		p := get(Paging{Limit: 2})
		wantIDs(t, "newest", p, n[3], n[2])
		p = get(Paging{Limit: 2, UntilID: p.Last})
		wantIDs(t, "older", p, n[1], n[0])
		p = get(Paging{Limit: 2, UntilID: p.Last})
		wantIDs(t, "end", p)
		p = get(Paging{Limit: 2, SinceID: n[0]})
		wantIDs(t, "newer than the oldest", p, n[1], n[2])
		// Misskey can add replies here, though none were asked for.
		p = get(Paging{Limit: 1, SinceID: p.Last})
		wantIDs(t, "newer still", p, n[3])
		wantIDs(t, "between", get(Paging{SinceID: n[0], UntilID: n[3]}), n[2], n[1])
		wantIDs(t, "with replies", must(a.UserNotes(ctx, a.ID, true, Paging{Limit: 1}))(t), reply.ID)
	})
}

func TestMisskeyThread(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		first := a.post(t, NewNote{Text: "first", CW: "careful"})
		if first.CW == nil || *first.CW != "careful" || first.Visibility != VisibilityPublic || first.CreatedAt.IsZero() {
			t.Errorf("got %+v", first)
		}
		second := a.post(t, NewNote{Text: "second", ReplyID: first.ID, LocalOnly: in.TakesWithNotes(t, "localOnly")})
		third := a.post(t, NewNote{Text: "third", ReplyID: second.ID})
		quote := a.post(t, NewNote{Text: "quote", RenoteID: first.ID})
		renote := a.post(t, NewNote{RenoteID: first.ID})
		if !renote.IsPureRenote() || quote.IsPureRenote() || renote.Renote == nil || renote.Renote.ID != first.ID || second.LocalOnly != in.TakesWithNotes(t, "localOnly") {
			t.Errorf("got renote %+v, quote %+v, reply %+v", renote, quote, second)
		}
		if n := must(a.Note(ctx, third.ID))(t); n.Reply == nil || n.Reply.ID != second.ID {
			t.Errorf("got %+v", n)
		}
		wantIDs(t, "children", must(a.NoteChildren(ctx, first.ID, Paging{}))(t), quote.ID, second.ID)
		wantIDs(t, "children until", must(a.NoteChildren(ctx, first.ID, Paging{UntilID: quote.ID, Limit: 5}))(t), second.ID)
		wantIDs(t, "conversation", must(a.NoteConversation(ctx, third.ID, 10, 0))(t), second.ID, first.ID)
		wantIDs(t, "conversation from the second", must(a.NoteConversation(ctx, third.ID, 1, 1))(t), first.ID)

		check(t, a.DeleteNote(ctx, second.ID))
		eventually(t, "the note is gone", func() bool {
			_, err := a.Note(ctx, second.ID)
			return errors.Is(err, ErrNotFound)
		})
		if n, err := a.Note(ctx, third.ID); err == nil && n.Reply != nil {
			t.Errorf("got a reply to a deleted note: %+v", n.Reply)
		}
	})
}

func TestMisskeyDeleteRenote(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		note := a.post(t, NewNote{Text: "note"})
		quote := a.post(t, NewNote{Text: "quote", RenoteID: note.ID})
		renote := a.post(t, NewNote{RenoteID: note.ID})
		check(t, a.DeleteNote(ctx, renote.ID))
		eventually(t, "the renote is gone", func() bool {
			_, err := a.Note(ctx, renote.ID)
			return errors.Is(err, ErrNotFound)
		})
		for name, n := range map[string]Note{"note": note, "quote": quote} {
			if _, err := a.Note(ctx, n.ID); err != nil {
				t.Errorf("the %s: %v", name, err)
			}
		}
	})
}

func TestMisskeyInvisibleNote(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a, b, c := newAccount(t, in), newAccount(t, in), newAccount(t, in)
		n := a.post(t, NewNote{Text: "for b", Visibility: VisibilitySpecified, VisibleUserIDs: []string{b.ID}})
		if got := must(b.Note(ctx, n.ID))(t); got.Visibility != VisibilitySpecified || !slices.Equal(got.VisibleUserIDs, []string{b.ID}) {
			t.Errorf("got %+v", got)
		}
		// Some servers do not admit that it exists.
		if got, err := c.Note(ctx, n.ID); !errors.Is(err, ErrNotFound) && (err != nil || !got.IsHidden || got.Text != nil || got.IsPureRenote()) {
			t.Errorf("got %+v and %v, want it hidden", got, err)
		}
	})
}

func TestMisskeyReactions(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		n := a.post(t, NewNote{Text: "react"})
		check(t, a.React(ctx, n.ID, "👍"))
		if err := a.React(ctx, n.ID, "👍"); err != nil { // Some servers take it.
			wantCode(t, err, ErrRefused, "ALREADY_REACTED")
		}
		check(t, a.React(ctx, n.ID, "🎉"))
		n = must(a.Note(ctx, n.ID))(t)
		if n.MyReaction != "🎉" || n.Reactions["🎉"] != 1 || n.Reactions["👍"] != 0 {
			t.Errorf("got %q of %v", n.MyReaction, n.Reactions)
		}
		check(t, a.Unreact(ctx, n.ID))
		if n = must(a.Note(ctx, n.ID))(t); n.MyReaction != "" || n.Reactions["🎉"] != 0 {
			t.Errorf("got %q of %v", n.MyReaction, n.Reactions)
		}
		_, err := a.Note(ctx, "0")
		wantCode(t, err, ErrNotFound, "NO_SUCH_NOTE")
		wantCode(t, a.React(ctx, "0", "👍"), ErrNotFound, "NO_SUCH_NOTE")
	})
}

func TestMisskeyPoll(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		end := time.Now().Add(time.Hour).Truncate(time.Millisecond)
		n := a.post(t, NewNote{Text: "?", Poll: &NewPoll{Choices: []string{"a", "b", "c"}, Multiple: true, ExpiresAt: end}})
		if n.Poll == nil || !n.Poll.Multiple || n.Poll.ExpiresAt == nil || !n.Poll.ExpiresAt.Equal(end) {
			t.Fatalf("got %+v", n.Poll)
		}
		check(t, a.Vote(ctx, n.ID, 2))
		check(t, a.Vote(ctx, n.ID, 0))
		wantCode(t, a.Vote(ctx, n.ID, 0), ErrRefused, "ALREADY_VOTED")
		want := []PollChoice{{"a", 1, true}, {"b", 0, false}, {"c", 1, true}}
		if n = must(a.Note(ctx, n.ID))(t); !slices.Equal(n.Poll.Choices, want) {
			t.Errorf("got %+v, want %+v", n.Poll.Choices, want)
		}
		if n = a.post(t, NewNote{Text: "?", Poll: &NewPoll{Choices: []string{"a", "b"}}}); n.Poll == nil || n.Poll.ExpiresAt != nil {
			t.Errorf("got %+v, want a poll without an end", n.Poll)
		}
		if n = a.post(t, NewNote{RenoteID: n.ID, Poll: &NewPoll{Choices: []string{"a", "b"}}}); n.IsPureRenote() {
			t.Error("a quote with nothing but a poll is taken for a renote")
		}
	})
}

func TestMisskeyUpload(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		data := pngFile(t)
		const name = "写真 \"1\".png"
		f := must(a.Upload(ctx, NewFile{
			Name: name, Comment: "説明", Sensitive: true, Size: int64(len(data)), Content: bytes.NewReader(data),
		}))(t)
		if f.Name != name || f.Comment != "説明" || !f.Sensitive || f.Type != "image/png" || f.Size != int64(len(data)) ||
			f.Properties.Width != 3 || f.Properties.Height != 2 || f.URL == "" {
			t.Errorf("got %+v", f)
		}
		f = must(a.DescribeFile(ctx, f.ID, "", false))(t)
		if f.Comment != "" || f.Sensitive || f.Name != name {
			t.Errorf("got %+v", f)
		}
		f = must(a.DescribeFile(ctx, f.ID, "again", true))(t)
		if f.Comment != "again" || !f.Sensitive {
			t.Errorf("got %+v", f)
		}
		_, err := a.DescribeFile(ctx, "0", "", false)
		wantCode(t, err, ErrNotFound, "NO_SUCH_FILE")
		// The same content is a file of its own, and its size need not be
		// known.
		again := must(a.Upload(ctx, NewFile{Content: bytes.NewReader(data)}))(t)
		if again.ID == f.ID || again.Sensitive || again.Comment != "" || again.Name == "" || again.Name == "blob" {
			t.Errorf("got %+v", again)
		}
		n := a.post(t, NewNote{FileIDs: []string{f.ID, again.ID}})
		if len(n.Files) != 2 || n.Files[0].ID != f.ID || !n.Files[0].Sensitive || n.Text != nil {
			t.Errorf("got %+v", n)
		}
		svg := `<svg xmlns="http://www.w3.org/2000/svg" width="10.5" height="4"/>`
		must(a.Upload(ctx, NewFile{Name: "a.svg", Content: strings.NewReader(svg)}))(t)

		without := instanceClient(t, in, in.NewToken(t, a.Account, "read:account"))
		_, err = without.Upload(ctx, NewFile{Name: "a", Content: strings.NewReader(strings.Repeat("a", 1<<20))})
		wantCode(t, err, ErrPermissionMissing, "PERMISSION_DENIED")
	})
}

func TestMisskeyUsers(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a, b := newAccount(t, in), newAccount(t, in)
		check(t, in.Call(ctx, b.NativeToken, "i/update", map[string]any{
			"name": "B", "description": "about", "birthday": "2000-01-02",
			"fields": []map[string]string{{"name": "k", "value": "v"}},
		}, nil))
		check(t, a.Follow(ctx, b.ID))
		wantCode(t, a.Follow(ctx, b.ID), ErrRefused, "ALREADY_FOLLOWING")

		u := must(a.UserByName(ctx, b.Username, ""))(t)
		if u.ID != b.ID || u.Name != "B" || u.Description != "about" || u.Birthday != "2000-01-02" ||
			!slices.Equal(u.Fields, []ProfileField{{"k", "v"}}) || u.FollowersVisibility != "public" {
			t.Errorf("got %+v", u)
		}
		if u.IsFollowing == nil || !*u.IsFollowing || u.IsFollowed {
			t.Errorf("got the relation %+v", u)
		}
		if u := must(b.UserByID(ctx, a.ID))(t); u.IsFollowing == nil || *u.IsFollowing || !u.IsFollowed {
			t.Errorf("got the relation %+v", u)
		}
		if u := must(instanceClient(t, in, "").UserByID(ctx, b.ID))(t); u.IsFollowing != nil {
			t.Error("got a relation without an account")
		}

		followers := must(a.Followers(ctx, b.ID, Paging{Limit: 5}))(t)
		if len(followers.Items) != 1 || followers.Items[0].Follower == nil || followers.Items[0].Follower.ID != a.ID {
			t.Errorf("got %+v", followers)
		}
		following := must(a.Following(ctx, a.ID, Paging{}))(t)
		if len(following.Items) != 1 || following.Items[0].Followee == nil || following.Items[0].Followee.ID != b.ID {
			t.Errorf("got %+v", following)
		}
		if p := must(a.Following(ctx, a.ID, Paging{UntilID: following.Last}))(t); len(p.Items) != 0 {
			t.Errorf("got %+v after the last one", p)
		}

		check(t, a.Unfollow(ctx, b.ID))
		wantCode(t, a.Unfollow(ctx, b.ID), ErrRefused, "NOT_FOLLOWING")
		_, err := a.UserByName(ctx, "nobody_at_all", "")
		wantCode(t, err, ErrNotFound, "NO_SUCH_USER")

		suspended := newAccount(t, in)
		check(t, in.Call(ctx, in.Admin.NativeToken, "admin/suspend-user", map[string]string{"userId": suspended.ID}, nil))
		_, err = a.UserByID(ctx, suspended.ID)
		checkError(t, err, ErrNotFound)

		check(t, in.Call(ctx, b.NativeToken, "i/update", map[string]string{"followersVisibility": "private"}, nil))
		_, err = a.Followers(ctx, b.ID, Paging{})
		wantCode(t, err, ErrRefused, "FORBIDDEN")
	})
}

func TestMisskeyFollowRequests(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a, locked := newAccount(t, in), newAccount(t, in)
		check(t, in.Call(ctx, locked.NativeToken, "i/update", map[string]bool{"isLocked": true}, nil))
		request := func() {
			t.Helper()
			check(t, a.Follow(ctx, locked.ID))
			if u := must(a.UserByID(ctx, locked.ID))(t); !u.IsLocked || *u.IsFollowing || !u.HasPendingRequestFromMe {
				t.Errorf("got %+v, want a pending request", u)
			}
			p := must(locked.FollowRequests(ctx, Paging{Limit: 5}))(t)
			if len(p.Items) != 1 || p.Items[0].Follower.ID != a.ID || p.Dropped != 0 {
				t.Errorf("got %+v", p)
			}
		}

		request()
		if me := must(locked.Me(ctx))(t); !me.HasFollowRequests {
			t.Error("the account does not show that it has requests")
		}
		check(t, a.CancelFollowRequest(ctx, locked.ID))
		wantCode(t, a.CancelFollowRequest(ctx, locked.ID), ErrNotFound, "FOLLOW_REQUEST_NOT_FOUND")
		wantCode(t, locked.AcceptFollowRequest(ctx, a.ID), ErrNotFound, "NO_FOLLOW_REQUEST")

		request()
		check(t, locked.RejectFollowRequest(ctx, a.ID))
		if u := must(a.UserByID(ctx, locked.ID))(t); u.HasPendingRequestFromMe || *u.IsFollowing {
			t.Errorf("got %+v after the rejection", u)
		}

		request()
		check(t, locked.AcceptFollowRequest(ctx, a.ID))
		if u := must(a.UserByID(ctx, locked.ID))(t); !*u.IsFollowing {
			t.Errorf("got %+v after the acceptance", u)
		}
	})
}

func TestMisskeyNotifications(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a, b, c := newAccount(t, in), newAccount(t, in), newAccount(t, in)
		// Waits for their number, as reading them has a tight limit.
		unread := func(n int) {
			t.Helper()
			eventually(t, "notifications", func() bool { return must(a.Me(ctx))(t).UnreadNotifications == n })
		}
		unread(1) // about the token of the test
		check(t, a.MarkNotificationsRead(ctx))
		unread(0)

		n := a.post(t, NewNote{Text: "note"})
		reply := b.post(t, NewNote{Text: "reply", ReplyID: n.ID})
		find := func(typ NotificationType) Notification {
			t.Helper()
			p := must(a.Notifications(ctx, Paging{Limit: 20}))(t)
			if p.Dropped != 0 {
				t.Errorf("%d dropped", p.Dropped)
			}
			for _, item := range p.Items {
				if item.Type == typ {
					return item
				}
			}
			t.Fatalf("no %s in %+v", typ, p.Items)
			return Notification{}
		}
		unread(1)
		check(t, b.React(ctx, n.ID, "👍"))
		check(t, c.React(ctx, n.ID, "🎉"))
		unread(3)
		b.post(t, NewNote{RenoteID: n.ID})
		c.post(t, NewNote{RenoteID: n.ID})
		unread(5)

		if got := find(NotificationReply); got.Note == nil || got.Note.ID != reply.ID || got.User == nil || got.User.ID != b.ID {
			t.Errorf("got %+v", got)
		}
		if got := find(NotificationReaction); got.Note == nil || got.Note.ID != n.ID || got.Reaction != "🎉" || got.User.ID != c.ID {
			t.Errorf("got %+v", got)
		}
		if got := find(NotificationRenote); got.Note == nil || got.Note.RenoteID != n.ID || got.User.ID != c.ID {
			t.Errorf("got %+v", got)
		}

		if me := must(a.Me(ctx))(t); me.UnreadNotifications != 5 {
			t.Errorf("got %d unread ones after reading them, want 5", me.UnreadNotifications)
		}
		check(t, a.MarkNotificationsRead(ctx))
		unread(0)

		p := must(a.Notifications(ctx, Paging{Limit: 1}))(t)
		older := must(a.Notifications(ctx, Paging{UntilID: p.Last}))(t)
		if len(p.Items) != 1 || len(older.Items) == 0 || older.Items[0].ID >= p.Last {
			t.Errorf("got %+v and then %+v", p, older)
		}
		newer := must(a.Notifications(ctx, Paging{SinceID: older.Items[0].ID}))(t)
		if len(newer.Items) != 1 || newer.Last != p.Last {
			t.Errorf("got %+v, want what follows", newer)
		}
	})
}

func TestMisskeyMiAuth(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		anonymous := instanceClient(t, in, "")
		session := "mikao-test-" + a.ID
		if got := must(anonymous.CheckMiAuth(ctx, session))(t); got.OK || !got.Key.IsZero() {
			t.Errorf("got %+v before the approval", got)
		}
		// This is what Misskey's page does when the user approves.
		check(t, in.Call(ctx, a.NativeToken, "miauth/gen-token",
			map[string]any{"session": session, "name": "mikao", "permission": Permissions}, nil))
		got := must(anonymous.CheckMiAuth(ctx, session))(t)
		if !got.OK || got.User.ID != a.ID {
			t.Fatalf("got %+v", got)
		}
		client := instanceClient(t, in, got.Key.Reveal())
		if me := must(client.Me(ctx))(t); me.ID != a.ID {
			t.Errorf("the key belongs to %+v", me)
		}
		// Some servers note a moment after the answer that it was given out.
		time.Sleep(time.Second)
		if again := must(anonymous.CheckMiAuth(ctx, session))(t); again.OK {
			t.Error("the key was given out twice")
		}

		if in.KeysRevokeThemselves(t) {
			check(t, client.RevokeKey(ctx))
		} else {
			wantCode(t, client.RevokeKey(ctx), ErrRefused, "ACCESS_DENIED")
			in.Revoke(t, a.Account, got.Key.Reveal())
		}
		_, err := client.Me(ctx)
		wantCode(t, err, ErrKeyRefused, "AUTHENTICATION_FAILED")
		wantCode(t, client.RevokeKey(ctx), ErrKeyRefused, "AUTHENTICATION_FAILED")
		must(a.Me(ctx))(t) // the other key still works
	})
}

func TestMisskeyCheckPermissions(t *testing.T) {
	if len(Permissions) != len(misskeytest.Permissions) {
		t.Errorf("got %v and %v", Permissions, misskeytest.Permissions)
	}
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := in.NewAccount(t)
		n := account{instanceClient(t, in, a.Token), a, in}.post(t, NewNote{Text: "stays"})

		k := must(instanceClient(t, in, a.Token).CheckPermissions(ctx))(t)
		if !slices.Equal(k.Granted, Permissions) {
			t.Errorf("all: got %+v", k)
		}
		// Each permission alone, to tell every probe from the others.
		// The limits count per account.
		for _, p := range Permissions {
			t.Run(string(p), func(t *testing.T) {
				t.Parallel()
				b := in.NewAccount(t)
				k := must(instanceClient(t, in, in.NewToken(t, b, string(p))).CheckPermissions(t.Context()))(t)
				if !slices.Equal(k.Granted, []Permission{p}) || len(k.Missing) != len(Permissions)-1 {
					t.Errorf("got %+v", k)
				}
			})
		}
		// A second check at once runs into a limit and waits.
		k = must(instanceClient(t, in, in.NewToken(t, a)).CheckPermissions(ctx))(t)
		if !slices.Equal(k.Missing, Permissions) {
			t.Errorf("none: got %+v", k)
		}
		if me := must(instanceClient(t, in, a.Token).Me(ctx))(t); me.NotesCount != 1 || n.ID == "" {
			t.Errorf("the check changed something: %+v", me)
		}
	})
}

func TestMisskeyErrors(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		_, err := instanceClient(t, in, strings.Repeat("a", 32)).Me(ctx)
		wantCode(t, err, ErrKeyRefused, "AUTHENTICATION_FAILED")
		_, err = instanceClient(t, in, "").Me(ctx)
		wantCode(t, err, ErrRefused, "CREDENTIAL_REQUIRED")

		a := newAccount(t, in)
		reader := instanceClient(t, in, in.NewToken(t, a.Account, "read:account"))
		_, err = reader.CreateNote(ctx, NewNote{Text: "a", Visibility: VisibilityHome})
		wantCode(t, err, ErrPermissionMissing, "PERMISSION_DENIED")
		_, err = a.CreateNote(ctx, NewNote{Text: "a", Visibility: VisibilityHome, ReplyID: "0"})
		wantCode(t, err, ErrNotFound, "NO_SUCH_REPLY_TARGET")
		_, err = a.CreateNote(ctx, NewNote{Text: "a", Visibility: "circle"})
		wantCode(t, err, ErrRefused, "INVALID_PARAM")

		// One call a second; the second or third is too much. Servers that
		// limit everything have a test of their own.
		if in.Unlimited == "" {
			for range 5 {
				if err = a.DeleteNote(ctx, "0"); !errors.Is(err, ErrNotFound) {
					break
				}
			}
			wantCode(t, err, ErrRateLimited, "RATE_LIMIT_EXCEEDED")
			if d := details(t, err).RetryAfter; d != time.Second {
				t.Errorf("got RetryAfter %v", d)
			}
		}

		err = a.write(ctx, "no/such/endpoint", nil)
		checkError(t, err, ErrNotMisskey)
		if e := details(t, err); e.Status != http.StatusNotFound {
			t.Errorf("got %v", e)
		}

		check(t, in.Call(ctx, in.Admin.NativeToken, "admin/suspend-user", map[string]string{"userId": a.ID}, nil))
		eventually(t, "the suspension", func() bool { _, err := a.Me(ctx); return err != nil })
		_, err = a.Me(ctx)
		wantCode(t, err, ErrAccountSuspended, "YOUR_ACCOUNT_SUSPENDED")
	})
}

// A list may leave out what the account chose; see Note.forgetVotes.
func TestMisskeyVotesInLists(t *testing.T) {
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		ctx := t.Context()
		a := newAccount(t, in)
		n := a.post(t, NewNote{Text: "?", Poll: &NewPoll{Choices: []string{"a", "b"}}})
		check(t, a.Vote(ctx, n.ID, 1))
		wantCode(t, a.Vote(ctx, n.ID, 0), ErrRefused, "ALREADY_VOTED")
		p := must(a.UserNotes(ctx, a.ID, true, Paging{}))(t)
		if len(p.Items) != 1 || p.Items[0].Poll == nil {
			t.Fatalf("got %+v", p)
		}
		want := !in.Has(t, "admin/cw-user") // Misskey is to be believed.
		if got := p.Items[0].Poll.Choices; got[0].IsVoted || got[1].IsVoted != want {
			t.Errorf("in the list: got %+v", got)
		}
		if got := must(a.Note(ctx, n.ID))(t).Poll.Choices; got[0].IsVoted || !got[1].IsVoted {
			t.Errorf("the note alone: got %+v", got)
		}
	})
}
