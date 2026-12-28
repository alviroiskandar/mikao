package service_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/password"
	"mikao/internal/redistest"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// newCached is a fixture whose Service has a cache.
func newCached(t *testing.T, client *redis.Client) *connected {
	t.Helper()
	f := newConnected(t)
	f.cache(client, slog.New(slog.DiscardHandler))
	return f
}

// cache replaces the Service by one with an empty memory.
func (c *connected) cache(client *redis.Client, log *slog.Logger) {
	c.Service = service.New(c.pool, password.New(cheap, 4),
		service.WithMisskey(c.guard, secret.NewKeyring(c.keyFile)), service.WithCache(client, log))
}

// with uses a connection as its owner.
func (c *connected) with(connection service.Connection, use func(context.Context, *service.ActiveAccount) error) error {
	return service.UseConnection(c.Service, c.t.Context(), service.AsUser(connection.OwnerID), connection.ID, "account.test", use)
}

// profile reads the profile of the user "uma" through a connection.
func (c *connected) profile(connection service.Connection) (user misskey.UserDetail, err error) {
	err = c.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
		user, err = a.Profile(ctx, "iduma")
		return err
	})
	return user, err
}

func (c *connected) wantProfile(what string, connection service.Connection, seenBy string, calls int) {
	c.t.Helper()
	c.server.Calls()
	user, err := c.profile(connection)
	if err != nil || user.Name != "seen by "+seenBy {
		c.t.Errorf("%s: got %q, %v", what, user.Name, err)
	}
	if got := c.server.Calls(); len(got) != calls {
		c.t.Errorf("%s: the server was asked %v", what, got)
	}
}

// This is what the cache must never get wrong: one user would see what
// another one may see.
func TestAccountsOnOneServerShareNoAnswer(t *testing.T) {
	t.Parallel()
	for name, client := range map[string]*redis.Client{"with Redis": redistest.New(t), "without": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newCached(t, client)
			alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
			accounts := map[string]service.Connection{}
			accounts["ali"], _ = f.connect(alice, f.server, "ali")
			accounts["ali2"], _ = f.connect(alice, f.server, "ali2")
			accounts["bo"], _ = f.connect(bob, f.server, "bo")
			// The same account, connected by somebody else.
			shared, _ := f.connect(bob, f.server, "ali")

			var wg sync.WaitGroup
			for range 20 {
				for username, connection := range accounts {
					wg.Go(func() {
						user, err := f.profile(connection)
						if err != nil || user.Name != "seen by "+username {
							t.Errorf("%s got %q, %v", username, user.Name, err)
						}
					})
				}
			}
			wg.Wait()
			calls := 1
			if client != nil {
				if n := len(f.server.Calls()); n != len(accounts) {
					t.Errorf("%d calls", n)
				}
				calls = 0
			}
			for username, connection := range accounts {
				f.wantProfile(username, connection, username, calls)
			}
			f.wantProfile("another connection to the account", shared, "ali", 1)
		})
	}
}

func TestPermissionComesBeforeTheCache(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	root := f.add("root", authz.Superadmin)
	connection, _ := f.connect(alice, f.server, "ali")
	f.wantProfile("first", connection, "ali", 1)
	f.wantProfile("cached", connection, "ali", 0)

	refused := func(what string, want error) {
		t.Helper()
		_, err := f.profile(connection)
		wantError(t, what, err, want)
		if calls := f.server.Calls(); len(calls) != 0 {
			t.Errorf("%s: the server was asked %v", what, calls)
		}
	}
	for _, stranger := range []service.User{bob, root} {
		err := service.UseConnection(f.Service, t.Context(), service.AsUser(stranger.ID), connection.ID, "account.test",
			func(context.Context, *service.ActiveAccount) error {
				t.Errorf("%s got the account", stranger.Name)
				return nil
			})
		wantError(t, stranger.Name, err, service.ErrNotFound)
	}
	f.disable(service.AsUser(alice.ID), connection)
	refused("disabled by the owner", service.ErrDisabled)
	f.disable(service.AsUser(root.ID), connection)
	refused("disabled by an administrator", service.ErrDisabledByAdministrator)
	must(t, f.enable(commandLine, connection))
	f.exec("UPDATE connections SET key_refused = true WHERE id = $1", connection.ID)
	refused("invalid", service.ErrKeyInvalid)
	f.exec("UPDATE connections SET key_refused = false WHERE id = $1", connection.ID)
	f.exec("UPDATE users SET disabled = true WHERE id = $1", alice.ID)
	refused("the owner is disabled", service.ErrNotAllowed)
	f.exec("UPDATE users SET disabled = false WHERE id = $1", alice.ID)
	f.wantProfile("still cached", connection, "ali", 0)
	_, err := f.RemoveConnection(t.Context(), commandLine, connection.ID)
	must(t, err)
	f.server.Calls()
	refused("removed", service.ErrNotFound)
}

func TestNewKeyFindsNothingOfTheOldOne(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	f.wantProfile("first", connection, "ali", 1)
	// This read ends after the key was replaced.
	f.server.Before("users/show", func() {
		_, err := f.ReplaceKey(t.Context(), commandLine, connection.ID, config.NewSecret(f.server.AddKey("ali")))
		must(t, err)
	})
	err := f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
		_, err := a.Profile(ctx, "idother")
		return err
	})
	wantError(t, "the old key", err, misskey.ErrKeyRefused)
	f.wantState(connection.ID, "active")
	f.wantProfile("the new key", connection, "ali", 1)
	f.wantProfile("the new key, again", connection, "ali", 0)
}

func TestRefusedKeyInACachedRead(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	connection, key := f.connect(alice, f.server, "ali")
	f.server.Revoke(key)
	// All who wait for the call hear of it.
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := f.profile(connection); err == nil {
				t.Error("no error")
			}
		})
	}
	wg.Wait()
	f.wantState(connection.ID, "invalid")
}

func TestOwnChangesShowAtOnce(t *testing.T) {
	t.Parallel()
	client := redistest.New(t)
	f := newCached(t, client)
	alice := f.add("alice", authz.User)
	connection, key := f.connect(alice, f.server, "ali")
	follows := func(what string, want bool) {
		t.Helper()
		must(t, f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
			byID, err := a.Profile(ctx, "iduma")
			must(t, err)
			byName, err := a.ProfileByName(ctx, "uma", "")
			must(t, err)
			if *byID.IsFollowing != want || *byName.IsFollowing != want {
				t.Errorf("%s: following: %v by id, %v by name", what, *byID.IsFollowing, *byName.IsFollowing)
			}
			return nil
		}))
	}
	follows("before", false)
	f.server.Set(key, misskeytest.FakeKey{ID: "idali", Username: "ali", Permissions: misskeytest.Permissions, Follows: []string{"iduma"}})
	follows("changed elsewhere", false)

	// The command line is another process.
	server := f.Service
	f.cache(client, slog.New(slog.DiscardHandler))
	must(t, f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
		a.Changed(ctx)
		return nil
	}))
	f.Service = server
	follows("changed by mikao", true)
}

// A server knows the key and could put it anywhere.
func TestKeysDoNotGetIntoTheCache(t *testing.T) {
	t.Parallel()
	client := redistest.New(t)
	f := newCached(t, client)
	alice := f.add("alice", authz.User)
	connection, key := f.connect(alice, f.server, "ali")
	f.wantProfile("a harmless one", connection, "ali", 1)
	f.server.Set(key, misskeytest.FakeKey{ID: "idali", Username: "ali", Name: "I have " + key})
	err := f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
		_, err := a.Profile(ctx, "idother")
		return err
	})
	wantError(t, "a profile with the key", err, misskey.ErrNotMisskey)

	keys, err := client.Keys(t.Context(), "*"+connection.ID.String()+"*").Result()
	must(t, err)
	if len(keys) != 1 {
		t.Fatalf("keys: %v", keys)
	}
	entry, err := client.Get(t.Context(), keys[0]).Result()
	must(t, err)
	if !strings.Contains(entry, "seen by ali") || strings.Contains(entry, key) {
		t.Errorf("Redis has %q", entry)
	}
	if left := client.PTTL(t.Context(), keys[0]).Val(); left <= 0 || left > time.Minute {
		t.Errorf("it lasts %v", left)
	}
}

func TestServerDetails(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	ali, _ := f.connect(alice, f.server, "ali")
	bo, _ := f.connect(bob, f.server, "bo")
	other, _ := f.connect(bob, f.other, "bo")
	f.server.SetEmojis(map[string]string{
		"a": "https://misskey.example/a.png", "b": "https://misskey.example/b.png",
		"bad": "javascript:alert(1)", strings.Repeat("n", 200): "https://misskey.example/n.png",
	})
	want := map[string]string{"a": "https://misskey.example/a.png"}
	for range 3 {
		for _, connection := range []service.Connection{ali, bo} {
			must(t, f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
				meta, err := a.Server(ctx)
				if err != nil || meta.URI != f.server.URL {
					t.Errorf("got %+v, %v", meta, err)
				}
				got := a.EmojiURLs(ctx, "a", "bad", "unknown", strings.Repeat("n", 200))
				if !maps.Equal(got, want) {
					t.Errorf("got %v", got)
				}
				return nil
			}))
		}
	}
	// The fake server makes sure that no key was sent.
	calls := f.server.Calls()
	if slices.Sort(calls); !slices.Equal(calls, []string{"emojis", "meta"}) {
		t.Errorf("the server was asked %v", calls)
	}
	must(t, f.with(other, func(ctx context.Context, a *service.ActiveAccount) error {
		if got := a.EmojiURLs(ctx, "a"); got == nil || len(got) != 0 {
			t.Errorf("another server has %v", got)
		}
		return nil
	}))
}

// A page is shown without emoji if their server is down or slow, and does
// not wait every time.
func TestEmojiDoNotHoldUpAPage(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	var log bytes.Buffer
	f.cache(nil, slog.New(slog.NewTextHandler(&log, nil)))
	alice := f.add("alice", authz.User)
	down, _ := f.connect(alice, f.server, "ali")
	slow, _ := f.connect(alice, f.other, "ali")
	urls := func(connection service.Connection) (got map[string]string) {
		t.Helper()
		must(t, f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
			got = a.EmojiURLs(ctx, "a")
			return nil
		}))
		return got
	}

	f.server.SetDown(true)
	for range 5 {
		if got := urls(down); got == nil || len(got) != 0 {
			t.Errorf("got %v", got)
		}
	}
	if calls := f.server.Calls(); len(calls) != 2 { // A read is repeated once.
		t.Errorf("the server was asked %v", calls)
	}
	if n := strings.Count(log.String(), "emojis"); n == 0 || !strings.Contains(log.String(), f.server.Host) {
		t.Errorf("log:\n%s", log.String())
	}
	f.wantState(down.ID, "active")

	f.other.SetEmojis(map[string]string{"a": "https://misskey.example/a.png"})
	release := make(chan struct{})
	f.other.Before("emojis", func() { <-release })
	start := time.Now()
	if got := urls(slow); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	if took := time.Since(start); took < service.EmojiWait || took > 3*service.EmojiWait {
		t.Errorf("waited %v", took)
	}
	close(release)
	// The call went on.
	deadline := time.Now().Add(10 * time.Second)
	for len(urls(slow)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the emoji never came")
		}
	}
	if calls := f.other.Calls(); len(calls) != 1 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestListEmojis(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.SetEmojis(map[string]string{"a": "https://misskey.example/a.png", "b": "https://misskey.example/b.png", "c": "javascript:1"})
	f.server.SetEmojiDetails("b", map[string]any{
		"category": "Animals", "aliases": []string{"", "bee", strings.Repeat("x", 200)},
		"isSensitive": true, "localOnly": true, "roleIdsThatCanBeUsedThisEmojiAsReaction": []string{"r"},
	})
	got, err := f.ListEmojis(t.Context(), service.AsUser(alice.ID), c.ID)
	must(t, err)
	want := []service.Emoji{
		{Name: "a", URL: "https://misskey.example/a.png"},
		{Name: "b", URL: "https://misskey.example/b.png", Category: "Animals", Aliases: []string{"bee"}, Sensitive: true, LocalOnly: true, Restricted: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	_, err = f.ListEmojis(t.Context(), service.AsUser(f.add("bob", authz.User).ID), c.ID)
	wantError(t, "somebody else", err, service.ErrNotFound)
}

func TestHugeEmojiListIsCut(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	connection, _ := f.connect(f.add("alice", authz.User), f.server, "ali")
	urls := map[string]string{}
	for i := range 45_000 {
		urls[fmt.Sprintf("e%05d", i)] = fmt.Sprintf("https://misskey.example/%05d", i)
	}
	f.server.SetEmojis(urls)
	must(t, f.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
		var got map[string]string
		// The race detector makes this slow.
		for deadline := time.Now().Add(20 * time.Second); len(got) == 0 && time.Now().Before(deadline); {
			got = a.EmojiURLs(ctx, slices.Collect(maps.Keys(urls))...)
		}
		if len(got) < 30_000 || len(got) > 8<<20/220 || got["e00000"] != urls["e00000"] {
			t.Errorf("got %d", len(got))
		}
		return nil
	}))
	// What exceeds the limit of any answer is a failure, kept briefly.
	f.other.SetEmojis(map[string]string{"a": "https://misskey.example/" + strings.Repeat("a", 8<<20)})
	big, _ := f.connect(f.add("bob", authz.User), f.other, "bo")
	for range 3 {
		must(t, f.with(big, func(ctx context.Context, a *service.ActiveAccount) error {
			if got := a.EmojiURLs(ctx, "a"); len(got) != 0 {
				t.Errorf("got %d", len(got))
			}
			return nil
		}))
	}
	if calls := f.other.Calls(); len(calls) != 1 {
		t.Errorf("the server was asked %v", calls)
	}
}
