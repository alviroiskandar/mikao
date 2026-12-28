package cache

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"
	"uuid"

	"golang.org/x/sync/singleflight"

	"mikao/internal/netguard"
)

const (
	// failureLifetime is how long a server is left alone after a
	// failure. Until then every page would wait for it again.
	failureLifetime = 30 * time.Second
	// overhead is about what an entry takes besides its value.
	overhead = 512
)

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
	load    func(context.Context, netguard.Origin) (T, error)
	size    func(T) int
	flights singleflight.Group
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
func NewServers[T any](what string, limits Limits, log *slog.Logger, load func(context.Context, netguard.Origin) (T, error), size func(T) int) *Servers[T] {
	return &Servers[T]{
		what: what, limits: limits, load: load, size: size, log: log,
		entries: map[netguard.Origin]*serverEntry[T]{},
	}
}

// Get returns the answer of a server, for a user. It is shared: the
// caller must not change it. A failure is kept too, but not for long.
func (s *Servers[T]) Get(ctx context.Context, user uuid.UUID, server netguard.Origin) (T, error) {
	if e := s.find(server); e != nil {
		return e.value, e.err
	}
	return once(ctx, &s.flights, server.String(), func(ctx context.Context) (T, error) {
		// Another call may have ended since.
		if e := s.find(server); e != nil {
			return e.value, e.err
		}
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
	})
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
