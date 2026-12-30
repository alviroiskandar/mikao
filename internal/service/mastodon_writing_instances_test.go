//go:build mastodon

package service_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/mastodon"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// line is what lies between mikao and an instance. It can break.
type line struct {
	// cut has every answer to a new post get lost.
	cut atomic.Bool
	// before runs once, before the next post is passed on.
	before atomic.Pointer[func()]
	// after runs once, when the server has made the next post, and before
	// mikao gets to know of it.
	after atomic.Pointer[func()]
	posts atomic.Int32
	url   string
}

func newLine(t *testing.T, in *mastodontest.Instance) *line {
	t.Helper()
	target, err := url.Parse(in.URL)
	must(t, err)
	l := &line{}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target); r.Out.Host = target.Host },
		ModifyResponse: func(r *http.Response) error {
			if after := l.after.Load(); after != nil && isNewPost(r.Request) && l.after.CompareAndSwap(after, nil) {
				(*after)()
			}
			if l.cut.Load() && isNewPost(r.Request) {
				_, _ = io.Copy(io.Discard, r.Body) // The server has finished.
				return http.ErrAbortHandler
			}
			return nil
		},
		ErrorHandler: func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) },
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isNewPost(r) {
			l.posts.Add(1)
			if before := l.before.Swap(nil); before != nil {
				(*before)()
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	l.url = server.URL
	return l
}

func isNewPost(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/v1/statuses"
}

// writing is a mikao that writes with carol's account on an instance.
type writing struct {
	*acting
	line  *line
	guard *netguard.Guard
	owner service.User
	mark  string // in the text of every post
}

func newWriting(t *testing.T, in *mastodontest.Instance) *writing {
	t.Helper()
	f := newConnected(t)
	l := newLine(t, in)
	guard, err := netguard.New(strings.TrimPrefix(l.url, "http://"))
	must(t, err)
	w := &writing{line: l, guard: guard, mark: "mark" + mastodon.RandomSecret().Reveal()}
	f.Service = w.process(f)
	w.owner = f.add("alice", authz.User)
	c := insertConnection(t, f, in, w.owner, "carol", l.url, in.Scopes, in.Users[2].Token,
		"{read:account,read:notifications,write:notifications,write:following,write:notes,write:drive,write:reactions,write:votes}")
	w.acting = &acting{t, f, in, service.AsUser(w.owner.ID), c, in.Users[2], in.Users[3]}
	return w
}

// process is a mikao of its own on the same database.
func (w *writing) process(f *connected) *service.Service {
	return service.New(f.pool, password.New(cheap, 1), service.WithMisskey(w.guard, secret.NewKeyring(f.keyFile)))
}

func (w *writing) post(p service.Post) (service.Posted, error) {
	if p.Visibility == "" {
		p.Visibility = misskey.VisibilityHome
	}
	if p.Text != "" {
		p.Text += " " + w.mark
	}
	return w.f.Post(w.t.Context(), w.as, w.c.ID, service.NewSubmissionKey(), p)
}

func (w *writing) mustPost(p service.Post) service.Posted {
	w.t.Helper()
	posted, err := w.post(p)
	must(w.t, err)
	return posted
}

type remotePost struct {
	ID         string `json:"id"`
	Content    string `json:"content"`
	Visibility string `json:"visibility"`
	Language   string `json:"language"`
	Sensitive  bool   `json:"sensitive"`
	Media      []struct {
		ID string `json:"id"`
	} `json:"media_attachments"`
}

// made returns the posts of carol with some text, as the server has them.
func (w *writing) made(text string) (found []remotePost) {
	w.t.Helper()
	var all []remotePost
	w.call(w.mine, "GET", "/api/v1/accounts/"+w.mine.ID+"/statuses?limit=40", nil, &all)
	for _, p := range all {
		if strings.Contains(p.Content, text) {
			found = append(found, p)
		}
	}
	return found
}

func (w *writing) wantMade(what, text string, want int) {
	w.t.Helper()
	if got := w.made(text); len(got) != want {
		w.t.Errorf("%s: the server has %d posts, want %d: %+v", what, len(got), want, got)
	}
}

// Promise: nothing is posted twice, and what nobody knows stays unknown.
func TestMastodonWritingOnce(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		w := newWriting(t, in)
		ctx := t.Context()
		other := w.process(w.f)
		p := service.Post{Text: "clicked " + w.mark, Visibility: misskey.VisibilityHome}
		key := service.NewSubmissionKey()
		var clicks sync.WaitGroup
		for i := range 8 {
			clicks.Go(func() {
				s := []*service.Service{w.f.Service, other}[i%2]
				if _, err := s.Post(ctx, w.as, w.c.ID, key, p); err != nil {
					wantError(t, "a click", err, service.ErrStillSending)
				}
			})
		}
		clicks.Wait()
		w.wantMade("clicks in two processes", p.Text, 1)

		p.Text, key = "lost "+w.mark, service.NewSubmissionKey()
		w.line.cut.Store(true)
		_, err := w.f.Post(ctx, w.as, w.c.ID, key, p)
		wantError(t, "a lost answer", err, misskey.ErrOutcomeUnknown)
		w.line.cut.Store(false)
		for _, s := range []*service.Service{w.f.Service, other} {
			_, err = s.Post(ctx, w.as, w.c.ID, key, p)
			wantError(t, "asked again", err, misskey.ErrOutcomeUnknown)
		}
		w.wantMade("a lost answer", p.Text, 1)

		// A process that never hears of the outcome, as if it was killed. See
		// also TestMastodonOnTheCommandLine of the command.
		p.Text, key = "killed "+w.mark, service.NewSubmissionKey()
		made, release, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		hold := func() { close(made); <-release }
		w.line.after.Store(&hold)
		go func() {
			_, err := w.f.Post(ctx, w.as, w.c.ID, key, p)
			ended <- err
		}()
		<-made
		_, err = other.Post(ctx, w.as, w.c.ID, key, p)
		wantError(t, "while it is sent", err, service.ErrStillSending)
		w.f.exec("UPDATE submissions SET created_at = created_at - interval '3 minutes'")
		_, err = other.Post(ctx, w.as, w.c.ID, key, p)
		wantError(t, "after a while", err, misskey.ErrOutcomeUnknown)
		close(release)
		must(t, <-ended)
		w.wantMade("a process that was killed", p.Text, 1)

		// Scheduled ones, by two schedulers.
		plan := &planned{connected: w.f, owner: w.owner, actor: w.as, c: w.c}
		due := func(text string) service.ScheduledPost {
			return plan.due(w.c, text+" "+w.mark, time.Second)
		}
		var all []service.ScheduledPost
		for _, text := range []string{"one", "two", "three"} {
			all = append(all, due(text))
		}
		stop, stopOther := runScheduler(t, w.f.Service), runScheduler(t, other)
		for _, made := range all {
			plan.wait("a scheduled post", made, service.ScheduledPosted)
		}
		for _, text := range []string{"one", "two", "three"} {
			w.wantMade("scheduled", text+" "+w.mark, 1)
		}
		w.line.cut.Store(true)
		lost := due("cut")
		plan.wait("without an answer", lost, service.ScheduledUnknown)
		w.line.cut.Store(false)
		plan.wait("a later one", due("later"), service.ScheduledPosted)
		plan.want("it waits for its owner", lost, service.ScheduledUnknown, "no_answer")
		stop()
		stopOther()
		w.wantMade("scheduled, without an answer", "cut "+w.mark, 1)

		// Its owner says that it was not posted, and is wrong. The server still
		// knows the key: 5.0 answers with the first post, 4.7 with an error.
		_, err = w.f.ResolveScheduled(ctx, w.as, w.c.ID, lost.ID, 0, false)
		must(t, err)
		sent := w.line.posts.Load()
		stop = runScheduler(t, w.f.Service)
		plan.until("it was sent again", func() bool {
			state := plan.now(lost).State
			return w.line.posts.Load() > sent && (state == service.ScheduledPosted || state == service.ScheduledUnknown)
		})
		stop()
		w.wantMade("against better knowledge", "cut "+w.mark, 1)
	})
}

// Promise: nobody sees a post whom its author did not choose.
func TestMastodonWritingAudience(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		w := newWriting(t, in)
		ctx := t.Context()
		bob, dave := in.Users[1], w.other
		sees := func(who mastodontest.Account, id string) bool {
			return in.Call(ctx, who.Token, "GET", "/api/v1/statuses/"+id, nil, nil) == nil
		}

		direct := w.mustPost(service.Post{Text: "psst", Visibility: "specified", RecipientIDs: []string{dave.ID}})
		if !sees(dave, direct.ID) || sees(bob, direct.ID) || direct.Warning != "" || !strings.HasPrefix(*direct.Note.Text, "@dave psst") {
			t.Errorf("got %+v", direct)
		}
		for _, text := range []string{"ask @bob", "ask (@BOB)", "@bob"} {
			before := w.line.posts.Load()
			_, err := w.post(service.Post{Text: text, Visibility: "specified", RecipientIDs: []string{dave.ID}})
			wantInputError(t, text, err, "text", "@bob, who would get it")
			if w.line.posts.Load() != before {
				t.Errorf("%s: the server was asked to post it", text)
			}
		}
		w.mustPost(service.Post{Text: "a note to myself, @carol", Visibility: "specified"})

		// The server itself would accept wider ones.
		var private, theirs, locked remotePost
		w.call(dave, "POST", "/api/v1/statuses", map[string]any{"status": "@carol secret " + w.mark, "visibility": "direct"}, &private)
		w.call(dave, "POST", "/api/v1/statuses", map[string]any{"status": "@carol @bob hello " + w.mark, "visibility": "unlisted"}, &theirs)
		w.call(dave, "POST", "/api/v1/statuses", map[string]any{"status": "mine " + w.mark, "visibility": "public", "quote_approval_policy": "nobody"}, &locked)
		_, err := w.post(service.Post{Text: "wider", Visibility: "public", ReplyID: private.ID})
		wantInputError(t, "wider", err, "visibility", "cannot be wider")
		_, err = w.f.Renote(ctx, w.as, w.c.ID, service.NewSubmissionKey(), theirs.ID, "public")
		wantInputError(t, "a wider boost", err, "visibility", "cannot be wider")
		_, err = w.post(service.Post{Text: "quote", QuoteID: locked.ID})
		wantError(t, "a quote that the author does not allow", err, service.ErrNotToQuote)

		composer, err := w.f.ReadComposer(ctx, w.as, w.c.ID, theirs.ID, "")
		must(t, err)
		var names, ids []string
		for _, u := range composer.Target.Recipients {
			names, ids = append(names, u.Username), append(ids, u.ID)
		}
		if strings.Join(names, " ") != "dave bob" || composer.Visibility != misskey.VisibilityHome {
			t.Errorf("got %v, %s", names, composer.Visibility)
		}
		reply := w.mustPost(service.Post{Text: "answer", ReplyID: theirs.ID, RecipientIDs: ids})
		if len(reply.Note.Extra.Mentions) != 2 || reply.Warning != "" {
			t.Errorf("got %+v", reply)
		}

		// Without recipients, the text alone says who is told.
		reply = w.mustPost(service.Post{Text: "@bob answer", ReplyID: theirs.ID})
		if m := reply.Note.Extra.Mentions; len(m) != 1 || m[0].Username != "bob" || reply.Warning != "" {
			t.Errorf("got %+v", reply)
		}

		// The names of others while one types them, and their photos.
		for _, text := range []string{"@bo", "@bob@" + w.c.Host, "@bo@" + w.c.Host[:4]} {
			found, err := w.f.SuggestUsers(ctx, w.as, w.c.ID, text)
			must(t, err)
			if !slices.ContainsFunc(found, func(u misskey.User) bool { return u.ID == ids[1] && u.Host == "" }) {
				t.Errorf("%s: got %+v", text, found)
			}
		}
		photos, err := w.f.UserPhotos(ctx, w.as, w.c.ID, ids)
		if must(t, err); len(photos) != 2 {
			t.Errorf("got %v", photos)
		}

		// What the settings of the account say is shown, and does not decide.
		set := func(privacy, language string) {
			w.call(w.mine, "PATCH", "/api/v1/accounts/update_credentials", map[string]any{
				"source": map[string]any{"privacy": privacy, "language": language, "sensitive": privacy == "private"},
			}, nil)
		}
		set("private", "id")
		defer set("public", "")
		rules, err := w.f.ReadPostRules(ctx, w.as, w.c.ID)
		must(t, err)
		if rules.Defaults != (service.PostDefaults{Visibility: "followers", Sensitive: true, Language: "id"}) {
			t.Errorf("got %+v", rules.Defaults)
		}
		w.mustPost(service.Post{Text: "with settings", Visibility: "public", Language: "de"})
		if got := w.made("with settings " + w.mark); len(got) != 1 || got[0].Visibility != "public" || got[0].Language != "de" || got[0].Sensitive {
			t.Errorf("got %+v", got)
		}

		// The server drops the name of somebody whom the account blocks.
		w.call(w.mine, "POST", "/api/v1/accounts/"+dave.ID+"/block", nil, nil)
		blocked, err := w.post(service.Post{Text: "blocked", Visibility: "specified", RecipientIDs: []string{dave.ID}})
		w.call(w.mine, "POST", "/api/v1/accounts/"+dave.ID+"/unblock", nil, nil)
		must(t, err)
		if !strings.Contains(blocked.Warning, "1 of 1 do not get it") {
			t.Errorf("got %q", blocked.Warning)
		}
	})
}

// Promise: no post goes out without its files.
func TestMastodonWritingFiles(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		w := newWriting(t, in)
		ctx := t.Context()
		upload := func(name string, data []byte) misskey.DriveFile {
			t.Helper()
			file, err := w.f.UploadFile(ctx, w.as, w.c.ID, service.NewFile{Name: name, Description: "A picture", Size: int64(len(data)), Content: bytes.NewReader(data)})
			must(t, err)
			return file
		}
		var picture bytes.Buffer
		must(t, png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 40, 30))))
		// What the server does after a day.
		forget := func(file misskey.DriveFile) { w.call(w.mine, "DELETE", "/api/v1/media/"+file.ID, nil, nil) }

		one, two := upload("a.png", picture.Bytes()), upload("b.png", picture.Bytes())
		if one.KeptUntil == nil || time.Until(*one.KeptUntil).Round(time.Hour) != 24*time.Hour || one.URL == "" {
			t.Errorf("got %+v", one)
		}
		posted := w.mustPost(service.Post{Text: "pictures", FileIDs: []string{one.ID, two.ID}, Sensitive: true})
		if n := posted.Note; len(n.Files) != 2 || n.Files[1].ID != two.ID || !n.Files[0].Sensitive || n.Files[0].Comment != "A picture" {
			t.Errorf("got %+v", n)
		}
		sound := upload("a.wav", silence(20))
		w.mustPost(service.Post{Text: "sound", FileIDs: []string{sound.ID}})

		gone := upload("c.png", picture.Bytes())
		forget(gone)
		_, err := w.post(service.Post{Text: "gone", FileIDs: []string{gone.ID}})
		wantError(t, "deleted before", err, service.ErrFileGone)
		last := upload("d.png", picture.Bytes())
		before := func() { forget(last) }
		w.line.before.Store(&before)
		_, err = w.post(service.Post{Text: "gone", FileIDs: []string{last.ID}})
		wantError(t, "deleted at the last moment", err, service.ErrFileGone)
		w.wantMade("without its file", "gone "+w.mark, 0)

		plan := &planned{connected: w.f, owner: w.owner, actor: w.as, c: w.c}
		schedule := func(at time.Time, file misskey.DriveFile) (service.ScheduledPost, error) {
			return w.f.Schedule(ctx, w.as, w.c.ID, service.NewSubmissionKey(), at, scheduledWith(service.Post{Text: "planned " + w.mark, Visibility: "home", FileIDs: []string{file.ID}}))
		}
		kept, deleted := upload("e.png", picture.Bytes()), upload("f.png", picture.Bytes())
		_, err = schedule(time.Now().Add(23*time.Hour+time.Minute), kept)
		wantInputError(t, "too late", err, "time", "a day after its upload")
		first, err := schedule(time.Now().Add(22*time.Hour), kept)
		must(t, err)
		second, err := schedule(time.Now().Add(22*time.Hour), deleted)
		must(t, err)
		forget(deleted)
		plan.moveTo(first, time.Second)
		plan.moveTo(second, time.Second)
		stop := runScheduler(t, w.f.Service)
		plan.wait("with its file", first, service.ScheduledPosted)
		plan.wait("without it", second, service.ScheduledFailed)
		stop()
		plan.want("without it", second, service.ScheduledFailed, "file_gone")
		if got := w.made("planned " + w.mark); len(got) != 1 || len(got[0].Media) != 1 || got[0].Media[0].ID != kept.ID {
			t.Errorf("got %+v", got)
		}
	})
}

// silence is a WAV file.
func silence(seconds int) []byte {
	const rate = 8000
	size := uint32(seconds * rate)
	var b bytes.Buffer
	b.WriteString("RIFF")
	for _, part := range []any{
		36 + size, []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate), uint16(1), uint16(8), []byte("data"), size,
		bytes.Repeat([]byte{128}, int(size)),
	} {
		_ = binary.Write(&b, binary.LittleEndian, part)
	}
	return b.Bytes()
}

func TestMastodonWritingActions(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		w := newWriting(t, in)
		ctx, f, as, id := t.Context(), w.f, w.as, w.c.ID
		var theirs remotePost
		w.call(w.other, "POST", "/api/v1/statuses", map[string]any{
			"status": "Which ones? " + w.mark, "visibility": "public",
			"poll": map[string]any{"options": []string{"a", "b", "c"}, "multiple": true, "expires_in": 600},
		}, &theirs)

		n, err := f.React(ctx, as, id, theirs.ID, "\u2764")
		if err != nil || n.MyReaction == "" {
			t.Errorf("got %+v, %v", n, err)
		}
		who, err := f.ReadNoteReactions(ctx, as, id, theirs.ID, "", service.PageRequest{Limit: 30})
		if err != nil || len(who.Users.Items) != 1 || who.Users.Items[0].User.ID != w.c.RemoteID || who.Users.Items[0].Type != "\u2764" || who.Users.Next != "" {
			t.Errorf("got %+v, %v", who.Users, err)
		}
		n, err = f.Unreact(ctx, as, id, theirs.ID)
		if err != nil || n.MyReaction != "" {
			t.Errorf("got %+v, %v", n, err)
		}
		n, err = f.Vote(ctx, as, id, theirs.ID, 0, 2)
		if err != nil || !n.Poll.Choices[0].IsVoted || n.Poll.Choices[1].IsVoted || !n.Poll.Choices[2].IsVoted || !n.Extra.VoteClosed {
			t.Errorf("got %+v, %v", n, err)
		}
		_, err = f.Vote(ctx, as, id, theirs.ID, 1)
		wantError(t, "vote again", err, service.ErrAlreadyVoted)

		boost, err := f.Renote(ctx, as, id, service.NewSubmissionKey(), theirs.ID, "")
		if err != nil || boost.Warning != "" || !boost.Note.IsPureRenote() || boost.Note.Visibility != "public" {
			t.Errorf("got %+v, %v", boost, err)
		}
		again, err := f.Renote(ctx, as, id, service.NewSubmissionKey(), theirs.ID, "")
		if err != nil || again.ID != boost.ID {
			t.Errorf("boost again: got %+v, %v", again, err)
		}
		must(t, f.TakeBackRenote(ctx, as, id, boost.ID))
		plan := &planned{connected: f, owner: w.owner, actor: as, c: w.c}
		plan.until("it can be boosted again", func() bool { // The server takes a moment.
			_, err = f.Renote(ctx, as, id, service.NewSubmissionKey(), theirs.ID, "")
			return err == nil
		})
		n, err = f.Unrenote(ctx, as, id, theirs.ID)
		if err != nil || n.Extra.Renoted {
			t.Errorf("got %+v, %v", n, err)
		}
		quote := w.mustPost(service.Post{Text: "look", QuoteID: theirs.ID, Visibility: "public"})
		if quote.Note.Renote == nil || quote.Note.Renote.ID != theirs.ID || quote.Note.Extra.Quotable != misskey.QuotableYes {
			t.Errorf("got %+v", quote.Note)
		}
		_, err = w.post(service.Post{Text: "look", QuoteID: theirs.ID, Visibility: "specified"})
		wantInputError(t, "a direct quote", err, "recipients", "@dave")
		w.mustPost(service.Post{Text: "look", QuoteID: theirs.ID, Visibility: "specified", RecipientIDs: []string{w.other.ID}})

		poll := w.mustPost(service.Post{Text: "mine", CW: "careful", Poll: &service.PostPoll{Choices: []string{"x", "y"}, OpenFor: 300}})
		if n := poll.Note; n.Poll == nil || n.Poll.Multiple || !n.Extra.VoteClosed || *n.CW != "careful" {
			t.Errorf("got %+v", n)
		}
		_, err = f.Vote(ctx, as, id, poll.ID, 0)
		wantInputError(t, "one's own poll", err, "note", "own polls")
		// Its author gets to read it, though dave does not follow carol.
		private := w.mustPost(service.Post{Text: "look", QuoteID: theirs.ID, Visibility: "followers"})
		must(t, in.Call(ctx, w.other.Token, "GET", "/api/v1/statuses/"+private.ID, nil, nil))
		if err := in.Call(ctx, in.Users[1].Token, "GET", "/api/v1/statuses/"+private.ID, nil, nil); err == nil {
			t.Error("everybody can read a quote for followers")
		}
		must(t, f.DeleteNote(ctx, as, id, poll.ID))
		w.wantMade("deleted", "mine "+w.mark, 0)
		wantError(t, "somebody else's", f.DeleteNote(ctx, as, id, theirs.ID), service.ErrNotOwnNote)

		limits, err := f.ReadPostRules(ctx, as, id)
		must(t, err)
		if l := limits.Limits; l.TextLimit != 500 || l.URLLength != 23 || l.MaxFiles != 4 || l.MaxChoices != 4 || l.MinOpenFor != 300 || !l.PollsEnd || l.ImageLimit == 0 {
			t.Errorf("got %+v", l)
		}
		_, err = f.ListEmojis(ctx, as, id)
		must(t, err)
	})
}
