package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mikao/internal/cache"
	"mikao/internal/db"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// activeAccount is a connected account that the actor may use now. Only
// useConnection hands it out, after it has looked in the database, so
// nothing in the cache can be reached without that.
//
// The methods of the client always ask the server. Those declared here
// may answer from the cache.
type activeAccount struct {
	*misskey.Client
	service    *Service
	connection db.Connection
	origin     netguard.Origin
}

func (s *Service) activeAccount(c db.Connection) (*activeAccount, error) {
	origin, err := s.origin(c)
	if err != nil {
		return nil, err
	}
	client, err := s.client(c)
	if err != nil {
		return nil, err
	}
	return &activeAccount{client, s, c, origin}, nil
}

func (a *activeAccount) cached() cache.Connection {
	return cache.ForConnection(a.connection.ID, a.connection.KeyGeneration)
}

// cachedRead answers from what the account has read before, or else asks
// the server. question has everything that the answer depends on besides
// the account.
func cachedRead[T any](ctx context.Context, a *activeAccount, kind cache.Kind[T], question []string, ask func(context.Context) (T, error)) (T, error) {
	return cache.Get(ctx, a.service.answers, a.cached(), kind, question, func(ctx context.Context) (T, error) {
		var none T
		answer, err := ask(ctx)
		if err != nil {
			return none, err
		}
		if err := a.checkAnswer(answer); err != nil {
			return none, fmt.Errorf("%q: %w", question, err)
		}
		return answer, nil
	})
}

// changed must be called after the account was used to change something
// that a cached answer tells, also if the outcome is unknown. Otherwise
// the user would not see their own change for a while.
//
// It drops everything of the account. That costs a few calls after a rare
// event, and nobody has to know which answers a change shows in: following
// somebody changes two profiles, each of which can be cached by id and by
// name.
func (a *activeAccount) changed(ctx context.Context) {
	a.service.answers.Drop(ctx, a.cached())
}

// profiles are kept long enough for going back and forth between pages.
// What the user does in other programs shows after this time.
var profiles = cache.NewKind[misskey.UserDetail]("profile", time.Minute)

// profile is UserByID, from the cache if possible.
func (a *activeAccount) profile(ctx context.Context, id string) (misskey.UserDetail, error) {
	return cachedRead(ctx, a, profiles, []string{"id", id}, func(ctx context.Context) (misskey.UserDetail, error) {
		return a.UserByID(ctx, id)
	})
}

// profileByName is UserByName, from the cache if possible.
func (a *activeAccount) profileByName(ctx context.Context, username, host string) (misskey.UserDetail, error) {
	return cachedRead(ctx, a, profiles, []string{"name", username, host}, func(ctx context.Context) (misskey.UserDetail, error) {
		return a.UserByName(ctx, username, host)
	})
}

// What servers tell everybody changes when an administrator changes it.
// Misskey itself allows caching the emoji for an hour; new ones should
// show sooner.
const serverLifetime = 15 * time.Minute

var (
	metaLimits  = cache.Limits{Lifetime: serverLifetime, Total: 4 << 20, PerUser: 256 << 10}
	emojiLimits = cache.Limits{Lifetime: serverLifetime, Total: 64 << 20, PerUser: 16 << 20}
)

const (
	// serverCalls is how many calls for what is kept here may run at once,
	// and serverCallsPerUser how many of them for one user. While it runs,
	// each can take several times the size of an answer.
	serverCalls        = 8
	serverCallsPerUser = 2
	// maxEmojis is the size of the emoji of one server, in bytes as
	// emojiSize counts them. That is enough for more than 20000.
	maxEmojis = 4 << 20
	// maxEmojiName is far beyond the length of any real name.
	maxEmojiName = 128
	// emojiWait limits how long a page waits for the emoji.
	emojiWait = 2 * time.Second
)

// server describes the account's server. It can take as long as the
// context allows, if the server or others are slow. A page should not wait
// that long for details it can do without.
func (a *activeAccount) server(ctx context.Context) (misskey.Meta, error) {
	return a.service.metas.Get(ctx, a.connection.OwnerID, a.origin)
}

// detailsWait limits how long somebody waits for the limits of a server.
const detailsWait = 2 * time.Second

// limits returns the server's limits as far as it tells them soon.
func (a *activeAccount) limits(ctx context.Context) misskey.Meta {
	ctx, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	meta, err := a.server(ctx)
	if err != nil {
		return misskey.Meta{} // The cache has logged it.
	}
	return meta
}

// emojiURLs returns the URLs of those of the names that are custom emoji
// of the account's server. After the first time it only looks them up in
// memory. A page is of use without them, so there is no error: if the
// server does not answer soon, none is found, and the answer serves the
// next page.
func (a *activeAccount) emojiURLs(ctx context.Context, names []string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, emojiWait)
	defer cancel()
	found := map[string]string{}
	all, err := a.service.emojis.Get(ctx, a.connection.OwnerID, a.origin)
	if err != nil {
		return found // The cache has logged it.
	}
	for _, name := range names {
		if url, ok := all[name]; ok {
			found[name] = url
		}
	}
	return found
}

// lacksEmoji reports whether the account's server is known not to have a
// custom emoji.
func (a *activeAccount) lacksEmoji(ctx context.Context, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, emojiWait)
	defer cancel()
	all, err := a.service.emojis.Get(ctx, a.connection.OwnerID, a.origin)
	return err == nil && all[name] == "" && emojiSize(all) < maxEmojis
}

func (s *Service) loadMeta(ctx context.Context, server netguard.Origin) (misskey.Meta, error) {
	meta, err := misskey.New(s.guard, server, misskey.Key{}).Meta(ctx)
	if err != nil {
		return misskey.Meta{}, anonymousError(err)
	}
	for _, text := range []*string{&meta.Version, &meta.Name, &meta.URI, &meta.ThemeColor} {
		*text = storable(*text)
	}
	meta.IconURL = mediaURL(meta.IconURL)
	return meta, nil
}

func metaSize(m misskey.Meta) int {
	return len(m.Version) + len(m.Name) + len(m.URI) + len(m.IconURL) + len(m.ThemeColor)
}

// loadEmojis returns the URLs of a server's emoji by name. Those beyond
// maxEmojis are left out.
func (s *Service) loadEmojis(ctx context.Context, server netguard.Origin) (map[string]string, error) {
	urls := map[string]string{}
	size := 0
	_, err := misskey.New(s.guard, server, misskey.Key{}).Emojis(ctx, func(emoji misskey.Emoji) {
		url := mediaURL(emoji.URL)
		if url == "" || len(emoji.Name) > maxEmojiName || size > maxEmojis {
			return
		}
		if size += oneEmojiSize(emoji.Name, url); size <= maxEmojis {
			urls[emoji.Name] = url
		}
	})
	if err != nil {
		return nil, anonymousError(err)
	}
	return urls, nil
}

func emojiSize(urls map[string]string) int {
	size := 0
	for name, url := range urls {
		size += oneEmojiSize(name, url)
	}
	return size
}

// oneEmojiSize includes what a map takes for an entry.
func oneEmojiSize(name, url string) int { return len(name) + len(url) + 64 }

// anonymousError makes sure that a call without a key says nothing about
// the key of the connection it was made for.
func anonymousError(err error) error {
	if errors.Is(err, misskey.ErrKeyRefused) {
		return fmt.Errorf("a call without a key: %s: %w", err.Error(), misskey.ErrNotMisskey)
	}
	return err
}
