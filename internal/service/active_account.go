package service

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"mikao/internal/cache"
	"mikao/internal/db"
	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// activeAccount is a connected account that the actor may use now. Only
// useConnection hands it out, after it has looked in the database, so
// nothing in the cache can be reached without that.
//
// The methods of the server always ask it. Those declared here may answer
// from the cache.
type activeAccount struct {
	remoteServer
	service    *Service
	connection db.Connection
	origin     netguard.Origin
}

func (s *Service) activeAccount(c db.Connection) (*activeAccount, error) {
	origin, err := s.origin(c)
	if err != nil {
		return nil, err
	}
	server, err := s.server(c)
	if err != nil {
		return nil, err
	}
	return &activeAccount{server, s, c, origin}, nil
}

// can says what mikao can do with the account.
func (a *activeAccount) can() Abilities { return Software(a.connection.Software).abilities() }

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
var profiles = cache.NewKind[cachedProfile]("profile", time.Minute)

// cachedProfile keeps what misskey.UserDetail does not read from JSON, since a
// server could have written that. Here mikao itself has.
type cachedProfile struct {
	User  misskey.UserDetail
	Extra *cachedExtra
}

type cachedExtra misskey.UserExtra

// cachedUser is cachedRead for a profile.
func (a *activeAccount) cachedUser(ctx context.Context, question []string, ask func(context.Context) (misskey.UserDetail, error)) (misskey.UserDetail, error) {
	found, err := cachedRead(ctx, a, profiles, question, func(ctx context.Context) (cachedProfile, error) {
		user, err := ask(ctx)
		return cachedProfile{user, (*cachedExtra)(user.Extra)}, err
	})
	found.User.Extra = (*misskey.UserExtra)(found.Extra)
	return found.User, err
}

// profile is UserByID, from the cache if possible.
func (a *activeAccount) profile(ctx context.Context, id string) (misskey.UserDetail, error) {
	return a.cachedUser(ctx, []string{"id", id}, func(ctx context.Context) (misskey.UserDetail, error) {
		return a.UserByID(ctx, id)
	})
}

// profileByName is UserByName, from the cache if possible.
func (a *activeAccount) profileByName(ctx context.Context, username, host string) (misskey.UserDetail, error) {
	return a.cachedUser(ctx, []string{"name", username, host}, func(ctx context.Context) (misskey.UserDetail, error) {
		return a.UserByName(ctx, username, host)
	})
}

// What servers tell everybody changes when an administrator changes it.
// Misskey itself allows caching the emoji for an hour; new ones should
// show sooner.
const serverLifetime = 15 * time.Minute

var (
	metaLimits  = cache.Limits{Lifetime: serverLifetime, Total: 4 << 20, PerUser: 256 << 10}
	emojiLimits = cache.Limits{Lifetime: serverLifetime, Total: 96 << 20, PerUser: 24 << 20}
	// Those of Mastodon servers are a tenth as many, and wanted only for
	// choosing one.
	mastodonEmojiLimits = cache.Limits{Lifetime: serverLifetime, Total: 24 << 20, PerUser: 12 << 20}
)

const (
	// serverCalls is how many calls for what is kept here may run at once,
	// and serverCallsPerUser how many of them for one user. While it runs,
	// each can take several times the size of an answer.
	serverCalls        = 8
	serverCallsPerUser = 2
	// maxEmojis is the size of the emoji of one server, in bytes as
	// emojiSize counts them. That is enough for about 20000.
	maxEmojis = 8 << 20
	// maxEmojiName is far beyond the length of any real name, category or
	// alias, and maxAliases beyond their number.
	maxEmojiName = 128
	maxAliases   = 32
	// emojiWait limits how long a page waits for the emoji.
	emojiWait = 2 * time.Second
)

// emojisNamed returns those of the names that are custom emoji of the
// account's server. After the first time it only looks them up in memory. A
// page is of use without them, so there is no error: if the server does not
// answer soon, none is found, and the answer serves the next page.
func (a *activeAccount) emojisNamed(ctx context.Context, names []string) map[string]Emoji {
	ctx, cancel := context.WithTimeout(ctx, emojiWait)
	defer cancel()
	found := map[string]Emoji{}
	all, err := a.service.emojis.Get(ctx, a.connection.OwnerID, a.origin)
	if err != nil {
		return found // The cache has logged it.
	}
	for _, name := range names {
		if at, ok := all.byName[name]; ok {
			found[name] = all.list[at]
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
	_, exists := all.byName[name]
	return err == nil && !all.cut && !exists
}

func (s *Service) loadMeta(ctx context.Context, server netguard.Origin) (misskey.Meta, error) {
	meta, err := s.describing(server).Meta(ctx)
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

// Emoji is a custom emoji of a server, which somebody can choose.
type Emoji struct {
	Name     string
	URL      string
	Category string // may be empty
	Aliases  []string
	// Sensitive ones are not accepted as reactions to some notes, and
	// LocalOnly ones only for notes of the same server.
	Sensitive bool
	LocalOnly bool
	// Restricted means that it takes a role to react with it.
	Restricted bool
}

// emojiList has the emoji of a server.
type emojiList struct {
	list   []Emoji        // in the server's order
	byName map[string]int // where they are in list
	cut    bool           // there are more
}

// ListEmojis returns the custom emoji of the account's server, which can be
// thousands. Everybody gets the same list, so callers must not change it.
func (s *Service) ListEmojis(ctx context.Context, actor Actor, id uuid.UUID) ([]Emoji, error) {
	var all emojiList
	err := s.useConnection(ctx, actor, id, ActionConnectionReadEmojis, func(ctx context.Context, a *activeAccount) (err error) {
		all, err = s.emojisFor(Software(a.connection.Software)).Get(ctx, a.connection.OwnerID, a.origin)
		return err
	})
	return all.list, err
}

// emojisFor returns what is kept of the emoji of servers of a kind.
func (s *Service) emojisFor(kind Software) *cache.Servers[emojiList] {
	if kind == SoftwareMastodon {
		return s.mastodonEmojis
	}
	return s.emojis
}

// loadEmojis returns the emoji of a server. Those beyond maxEmojis are left
// out.
func (s *Service) loadEmojis(ctx context.Context, server netguard.Origin) (emojiList, error) {
	all := emojiList{byName: map[string]int{}}
	size := 0
	_, err := s.describing(server).Emojis(ctx, func(e misskey.Emoji) { all.add(e, &size) })
	if err != nil {
		return emojiList{}, anonymousError(err)
	}
	return all, nil
}

// loadMastodonEmojis is loadEmojis for a Mastodon server. One that is closed to
// strangers tells none. Whoever knows the name of an emoji can write it all the
// same.
func (s *Service) loadMastodonEmojis(ctx context.Context, server netguard.Origin) (emojiList, error) {
	all := emojiList{byName: map[string]int{}}
	size := 0
	client := mastodon.New(s.guard, server, mastodon.Secret{}).WaitingOut(func() func() { return func() {} })
	_, err := client.Emojis(ctx, func(e mastodon.Emoji) {
		if e.VisibleInPicker {
			all.add(misskey.Emoji{Name: e.Shortcode, URL: e.URL, Category: e.Category}, &size)
		}
	})
	if err != nil && !errors.Is(err, mastodon.ErrLoginNeeded) {
		return emojiList{}, fromMastodon(err)
	}
	return all, nil
}

// add adds an emoji, unless size gets larger than maxEmojis.
func (all *emojiList) add(e misskey.Emoji, size *int) {
	emoji := Emoji{
		Name: e.Name, URL: mediaURL(e.URL), Sensitive: e.Sensitive, LocalOnly: e.LocalOnly, Restricted: len(e.ReactionRoleIDs) > 0,
	}
	if _, twice := all.byName[e.Name]; twice || emoji.URL == "" || len(e.Name) > maxEmojiName || all.cut {
		return
	}
	if len(e.Category) <= maxEmojiName {
		emoji.Category = e.Category
	}
	for _, alias := range e.Aliases[:min(len(e.Aliases), maxAliases)] {
		if alias != "" && len(alias) <= maxEmojiName {
			emoji.Aliases = append(emoji.Aliases, alias)
		}
	}
	if *size += oneEmojiSize(emoji); *size > maxEmojis {
		all.cut = true
		return
	}
	all.byName[emoji.Name] = len(all.list)
	all.list = append(all.list, emoji)
}

func emojiSize(all emojiList) int {
	size := 0
	for _, emoji := range all.list {
		size += oneEmojiSize(emoji)
	}
	return size
}

// oneEmojiSize includes what the map and the list take for an entry.
func oneEmojiSize(e Emoji) int {
	size := len(e.Name) + len(e.URL) + len(e.Category) + 192
	for _, alias := range e.Aliases {
		size += len(alias) + 16
	}
	return size
}

// anonymousError makes sure that a call without a key says nothing about
// the key of the connection it was made for.
func anonymousError(err error) error {
	if errors.Is(err, misskey.ErrKeyRefused) {
		return fmt.Errorf("a call without a key: %s: %w", err.Error(), misskey.ErrNotMisskey)
	}
	return err
}
