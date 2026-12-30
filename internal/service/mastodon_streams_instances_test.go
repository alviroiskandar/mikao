//go:build mastodon

package service_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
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

// watching is a mikao whose user has carol's account on an instance.
type watching struct {
	*acting
	log *lines
}

const allPermissions = "{read:account,read:notifications,write:notifications,write:following,write:notes,write:drive,write:reactions,write:votes}"

func newWatching(t *testing.T, in *mastodontest.Instance, origin, hosts, token string, times service.StreamTimes) *watching {
	t.Helper()
	f, log := newConnected(t), &lines{}
	guard, err := netguard.New(hosts)
	must(t, err)
	f.Service = service.New(f.pool, password.New(cheap, 1), service.WithMisskey(guard, secret.NewKeyring(f.keyFile)),
		service.WithStreams(slog.New(slog.NewTextHandler(log, nil)), times))
	t.Cleanup(f.CloseStreams)
	owner := f.add("alice", authz.User)
	c := insertConnection(t, f, in, owner, "carol", origin, in.Scopes, token, allPermissions)
	return &watching{&acting{t, f, in, service.AsUser(owner.ID), c, in.Users[2], in.Users[3]}, log}
}

// tokenOfItsOwn returns one of carol for mikao, as a token has 300 calls in 5
// minutes, and the tests need most of those of the seeded one. For other scopes,
// Mastodon gives another one.
func tokenOfItsOwn(t *testing.T, in *mastodontest.Instance) string {
	t.Helper()
	token, err := in.NewToken(t.Context(), "carol", strings.ReplaceAll(in.Scopes, " write:blocks", ""))
	must(t, err)
	return token
}

// say has an account post something, and returns the id.
func (r *watching) say(who mastodontest.Account, text string, more map[string]any) string {
	r.t.Helper()
	params := map[string]any{"status": text, "visibility": "public"}
	for name, value := range more {
		params[name] = value
	}
	var made remotePost
	r.call(who, http.MethodPost, "/api/v1/statuses", params, &made)
	return made.ID
}

func TestMastodonStreams(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		hosts, err := in.Hosts(t.Context())
		must(t, err)
		times := service.DefaultStreamTimes
		times.Look = 2 * time.Second
		f := newWatching(t, in, in.URL, hosts, tokenOfItsOwn(t, in), times)
		st, err := f.f.OpenStream(t.Context(), f.as, f.c.ID, service.ActionConnectionReadTimeline, nil)
		must(t, err)
		defer st.Close()
		r := reader{Stream: st, t: t}
		must(t, r.Follow(service.TimelineHome, service.TimelineLocal))
		// about returns the next event of a kind about a post.
		about := func(kind service.StreamEventKind, id string) service.StreamEvent {
			t.Helper()
			for {
				if e := r.next(kind); e.NoteID == id || kind == service.StreamNote && e.Note.ID == id {
					return e
				}
			}
		}
		for range 3 {
			r.next(service.StreamLive)
		}

		mark := mastodon.RandomSecret().Reveal()
		mine := f.say(f.mine, "live "+mark, nil)
		in2 := []service.TimelineName{about(service.StreamNote, mine).Timeline, about(service.StreamNote, mine).Timeline}
		slices.Sort(in2)
		if !slices.Equal(in2, []service.TimelineName{service.TimelineHome, service.TimelineLocal}) {
			t.Errorf("the post came in %v", in2)
		}
		must(t, r.Watch(mine))
		quote := f.say(f.other, "look "+mark, map[string]any{"quoted_status_id": mine})
		if n := about(service.StreamNote, quote).Note; n.Renote == nil || n.Renote.ID != mine || n.Extra.Quotable != misskey.QuotableYes {
			t.Errorf("a quote: got %+v", n)
		}
		answer := f.say(f.other, "@carol "+mark, map[string]any{"in_reply_to_id": mine, "visibility": "unlisted"})
		for {
			n := r.next(service.StreamNotification).Notification.Members[0]
			if n.Note == nil || n.Note.ID != answer {
				continue
			}
			if n.Type != misskey.NotificationReply || n.Note.Reply == nil || n.Note.Reply.ID != mine {
				t.Errorf("a reply: got %+v", n)
			}
			break
		}
		if e := r.next(service.StreamUnread); e.Unread == 0 {
			t.Errorf("got %+v", e)
		}

		// Nothing tells of a favourite; mikao looks.
		f.call(f.other, http.MethodPost, "/api/v1/statuses/"+mine+"/favourite", nil, nil)
		for len(about(service.StreamNoteChanged, mine).Note.Reactions) == 0 {
			continue
		}
		f.call(f.mine, http.MethodPut, "/api/v1/statuses/"+mine, map[string]any{"status": "edited " + mark}, nil)
		for !strings.HasPrefix(*about(service.StreamNoteChanged, mine).Note.Text, "edited") {
			continue
		}
		f.call(f.mine, http.MethodDelete, "/api/v1/statuses/"+mine, nil, nil)
		about(service.StreamNoteDeleted, mine)
		for _, id := range []string{quote, answer} {
			f.call(f.other, http.MethodDelete, "/api/v1/statuses/"+id, nil, nil)
		}
	})
}

// cable lies between mikao and an instance with its streams, and can be cut.
type cable struct {
	*httptest.Server
	isCut  atomic.Bool
	opened atomic.Int32
	// home and notifications count the calls for these lists.
	home, notifications atomic.Int32
}

func newCable(t *testing.T, in *mastodontest.Instance) *cable {
	t.Helper()
	hosts, err := in.Hosts(t.Context())
	must(t, err)
	web, streaming, _ := strings.Cut(hosts, ",")
	c := &cable{}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			host := web
			if r.In.URL.Path == "/api/v1/streaming" {
				host = streaming
			}
			r.SetURL(&url.URL{Scheme: "https", Host: host})
			r.Out.Host = host
			r.Out.Header.Del("Accept-Encoding")
		},
		ModifyResponse: func(r *http.Response) error {
			if r.Request.URL.Path != "/api/v2/instance" {
				return nil
			}
			data, err := io.ReadAll(r.Body)
			data = bytes.ReplaceAll(data, []byte("wss://"+streaming), []byte(strings.Replace(c.URL, "http", "ws", 1)))
			r.Body = io.NopCloser(bytes.NewReader(data))
			r.Header.Set("Content-Length", strconv.Itoa(len(data)))
			r.ContentLength = int64(len(data))
			return err
		},
	}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/timelines/home":
			c.home.Add(1)
		case "/api/v1/notifications":
			c.notifications.Add(1)
		}
		if r.URL.Path == "/api/v1/streaming" {
			if c.isCut.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			c.opened.Add(1)
			// The server of the proxy forgets a connection that was handed over.
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			go func() {
				for !c.isCut.Load() && sleepFor(ctx, 10*time.Millisecond) {
					continue
				}
				cancel()
			}()
			r = r.WithContext(ctx)
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(c.Close)
	return c
}

func sleepFor(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}

// wantAll is want in any order.
func (f *followed) wantAll(what string, want []string) {
	f.t.Helper()
	var got []string
	for range want {
		select {
		case one := <-f.told:
			got = append(got, one)
		case <-time.After(6 * forLong): // The jobs of a real server can take long.
			f.t.Fatalf("%s: got only %v, want %v", what, got, want)
		}
	}
	slices.Sort(got)
	f.told <- "" // so that want sees that nothing is left
	if !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		f.t.Errorf("%s: got %v, want %v", what, got, want)
	}
	f.want(what, "")
}

func TestMastodonStreamsAcrossABreak(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		between := newCable(t, in)
		times := service.DefaultStreamTimes
		times.Retry, times.RetryMax = 200*time.Millisecond, 500*time.Millisecond
		f := newWatching(t, in, between.URL, strings.TrimPrefix(between.URL, "http://"), tokenOfItsOwn(t, in), times)
		mark := mastodon.RandomSecret().Reveal()
		isMine := func(n *misskey.Note) bool { return n != nil && n.Text != nil && strings.Contains(*n.Text, mark) }
		home := newFollowed(t, func(ctx context.Context, tell func(bool, []string)) error {
			return f.f.FollowTimeline(ctx, f.as, f.c.ID, service.TimelineHome, "", func(arrived service.Followed[misskey.Note]) error {
				tell(arrived.Missed, noteIDs(slices.DeleteFunc(arrived.Items, func(n misskey.Note) bool { return !isMine(&n) })))
				return nil
			})
		})
		notifications := newFollowed(t, func(ctx context.Context, tell func(bool, []string)) error {
			return f.f.FollowNotifications(ctx, f.as, f.c.ID, func(arrived service.Followed[service.NotificationGroup]) error {
				for _, group := range arrived.Items {
					if note := group.Members[0].Note; isMine(note) {
						tell(arrived.Missed, []string{note.ID})
					}
				}
				return nil
			})
		})
		// Both look at first, and once more when the stream is live.
		soon(t, "both know what was there before", func() bool { return between.home.Load() >= 2 && between.notifications.Load() >= 2 })
		time.Sleep(time.Second)
		// A private mention would be held back, as carol does not follow dave.
		both := func() (string, string) {
			return f.say(f.mine, "a post "+mark, nil), f.say(f.other, "@carol "+mark, map[string]any{"visibility": "unlisted"})
		}
		var all []string
		tell := func(what string) {
			mine, theirs := both()
			all = append(all, mine, theirs)
			home.want(what, mine)
			notifications.want(what, theirs)
		}
		tell("by the stream")
		opened := between.opened.Load()
		between.isCut.Store(true)
		time.Sleep(300 * time.Millisecond)
		var mine, theirs []string
		for range 3 {
			a, b := both()
			mine, theirs = append(mine, a), append(theirs, b)
		}
		home.want("while it is cut")
		between.isCut.Store(false)
		// The server puts posts into its lists one by one, in any order.
		home.wantAll("after a break", mine)
		notifications.wantAll("after a break", theirs)
		tell("and then")
		if now := between.opened.Load(); opened != 1 || now != 2 {
			t.Errorf("%d and %d streams were opened", opened, now)
		}
		for i, id := range append(all, slices.Concat(mine, theirs)...) {
			who := f.mine
			if i < len(all) && i%2 == 1 || i >= len(all)+len(mine) {
				who = f.other
			}
			f.call(who, http.MethodDelete, "/api/v1/statuses/"+id, nil, nil)
		}
	})
}

func TestMastodonStreamsEndWithTheToken(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		hosts, err := in.Hosts(t.Context())
		must(t, err)
		// The seeded tokens have to stay valid. One for other scopes is another.
		token, err := in.NewToken(t.Context(), "carol", "read:accounts read:notifications read:statuses")
		must(t, err)
		times := service.DefaultStreamTimes
		times.Retry = 100 * time.Millisecond
		f := newWatching(t, in, in.URL, hosts, token, times)
		st, err := f.f.OpenStream(t.Context(), f.as, f.c.ID, service.ActionConnectionReadTimeline, nil)
		must(t, err)
		defer st.Close()
		r := reader{Stream: st, t: t}
		r.next(service.StreamLive)
		must(t, in.Call(t.Context(), "", http.MethodPost, "/oauth/revoke", map[string]any{
			"client_id": in.App.ClientID, "client_secret": in.App.ClientSecret, "token": token,
		}, nil))
		wantError(t, "a revoked token", r.ends(), service.ErrKeyInvalid)
		c, err := f.f.GetConnection(t.Context(), f.as, f.c.ID)
		if err != nil || c.State != service.StateInvalid {
			t.Errorf("got %v, %v", c.State, err)
		}
		if strings.Contains(f.log.String(), token) {
			t.Errorf("the log has the token:\n%s", f.log)
		}
	})
}
