package cache

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"sync"
	"time"
	"uuid"

	"golang.org/x/sync/singleflight"

	"mikao/internal/limiter"
	"mikao/internal/netguard"
)

const (
	// failureLifetime is how long a server is left alone after a
	// failure. Until then every page would wait for it again.
	failureLifetime = 30 * time.Second
	// overhead is about what an entry takes besides its value.
	overhead = 512
	// waitLimit is how long a call waits for those of its user to end, and
	// then again for those of everybody. callLimit is how long it may take,
	// repetitions included. Both waits and the call fit into fetchLimit.
	waitLimit = 30 * time.Second
	callLimit = 30 * time.Second
)

// ErrBusy means that a server was not asked, because too many calls to
// others did not end in time.
var ErrBusy = errors.New("too many calls to servers are running")

// Calls limits how many calls run at once in all the Servers that share
// it. Every answer takes memory while it is read, and goes on being read
// when nobody waits for it any more.
type Calls struct {
	users *limiter.PerUser
	all   chan struct{}
}

// NewCalls returns a Calls for this many calls at once of each user and
// of all together.
func NewCalls(perUser, all int) *Calls {
	return &Calls{limiter.NewPerUser(perUser), make(chan struct{}, all)}
}

// Limits bounds a Servers.
type Limits struct {
	Lifetime time.Duration
	// Total is the size of everything, and PerUser of what one user has
	// brought in, in bytes. Users choose servers, and may run any number
	// of them: a user who uses too much loses their own entries first.
	Total, PerUser int
}

// Servers caches one answer of each server that is the same for
// everybody.
type Servers[T any] struct {
	what    string
	limits  Limits
	calls   *Calls
	load    func(context.Context, netguard.Origin) (T, error)
	size    func(T) int
	turns   singleflight.Group // by user and server
	flights singleflight.Group // by server
	log     *slog.Logger

	mu      sync.Mutex
	entries map[netguard.Origin]*serverEntry[T]
}

type serverEntry[T any] struct {
	value T
	err   error
	user  uuid.UUID // who brought it in
	size  int
	end   time.Time
	used  time.Time
}

// NewServers returns an empty cache of what load returns. That must ask
// without a key and bound the size of its result, which size tells in
// bytes. what names it in the log.
func NewServers[T any](what string, limits Limits, calls *Calls, log *slog.Logger, load func(context.Context, netguard.Origin) (T, error), size func(T) int) *Servers[T] {
	return &Servers[T]{
		what: what, limits: limits, calls: calls, load: load, size: size, log: log,
		entries: map[netguard.Origin]*serverEntry[T]{},
	}
}

// Get returns the answer of a server, for a user. It is shared: the
// caller must not change it. A failure is kept too, but not for long.
//
// If too many calls are running, it waits. A caller who cannot should end
// ctx: the call is made all the same, for the next one who asks. After
// waitLimit the error is ErrBusy.
func (s *Servers[T]) Get(ctx context.Context, user uuid.UUID, server netguard.Origin) (T, error) {
	if e := s.find(server); e != nil {
		return e.value, e.err
	}
	// The user waits here for their own calls, before joining the call that
	// all users share. Otherwise somebody could begin many calls of slow
	// servers and then one of a server that others need too, and those
	// would wait as long.
	return once(ctx, &s.turns, user.String()+" "+server.String(), func(ctx context.Context) (T, error) {
		var none T
		waiting, cancel := context.WithTimeout(ctx, waitLimit)
		defer cancel()
		leave, err := s.calls.users.Enter(waiting, user)
		if err != nil {
			return none, s.busy(server)
		}
		defer leave()
		// Nothing may end this before the call, or the user would have
		// their place back too early. The call has its own limits.
		return once(context.WithoutCancel(ctx), &s.flights, server.String(), func(ctx context.Context) (T, error) {
			return s.call(ctx, user, server)
		})
	})
}

// Set keeps an answer that a user has got from a server in another way.
func (s *Servers[T]) Set(user uuid.UUID, server netguard.Origin, value T) {
	now := time.Now()
	s.put(server, &serverEntry[T]{value: value, user: user, size: overhead + s.size(value), end: now.Add(s.limits.Lifetime), used: now})
}

func (s *Servers[T]) call(ctx context.Context, user uuid.UUID, server netguard.Origin) (T, error) {
	select {
	case s.calls.all <- struct{}{}:
		defer func() { <-s.calls.all }()
	case <-time.After(waitLimit):
		var none T
		return none, s.busy(server)
	}
	// Another call may have ended since.
	if e := s.find(server); e != nil {
		return e.value, e.err
	}
	ctx, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	value, err := s.load(ctx, server)
	now := time.Now()
	e := &serverEntry[T]{value: value, err: err, user: user, size: overhead, end: now.Add(s.limits.Lifetime), used: now}
	if err != nil {
		s.log.Info("a server did not answer", "asked", s.what, "server", server.Host(), "error", err)
		e.end = now.Add(failureLifetime)
	} else {
		e.size += s.size(value)
	}
	s.put(server, e)
	return value, err
}

// busy is no failure of the server, so it is not kept.
func (s *Servers[T]) busy(server netguard.Origin) error {
	s.log.Info("too many calls are running to ask a server", "asked", s.what, "server", server.Host())
	return ErrBusy
}

func (s *Servers[T]) find(server netguard.Origin) *serverEntry[T] {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[server]
	now := time.Now()
	if e == nil || !now.Before(e.end) {
		return nil
	}
	e.used = now
	return e
}

func (s *Servers[T]) put(server netguard.Origin, e *serverEntry[T]) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.entries, func(_ netguard.Origin, old *serverEntry[T]) bool {
		return !e.used.Before(old.end)
	})
	s.entries[server] = e
	s.shrink(s.limits.PerUser, func(other *serverEntry[T]) bool { return other.user == e.user })
	s.shrink(s.limits.Total, func(*serverEntry[T]) bool { return true })
}

// shrink removes those of the entries that were not used for the longest
// time, until the rest fits into limit.
func (s *Servers[T]) shrink(limit int, among func(*serverEntry[T]) bool) {
	for {
		total := 0
		var oldest netguard.Origin
		var used time.Time
		for server, e := range s.entries {
			if !among(e) {
				continue
			}
			if total == 0 || e.used.Before(used) {
				oldest, used = server, e.used
			}
			total += e.size
		}
		if total <= limit {
			return
		}
		delete(s.entries, oldest)
	}
}
