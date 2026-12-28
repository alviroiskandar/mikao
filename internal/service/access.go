package service

import (
	"context"
	"log/slog"
	"sync"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"

	"mikao/internal/breaker"
)

// access tells whoever uses a session or a connection for long that they
// have to look again whether they still may. Every operation that can end
// that calls endsAccess, in this process or another one: the others hear of
// it through Redis.
//
// A message only says whose access it is about, and nobody relies on it:
// whoever hears it asks the database. So a forged one does no harm. One can
// also be lost, so everybody has to look from time to time anyway.
type access struct {
	redis   *redis.Client // nil if there is none
	breaker breaker.Breaker
	log     *slog.Logger

	mu        sync.Mutex
	watchers  map[*accessWatcher]bool
	listening *redis.PubSub
}

type accessWatcher struct {
	user uuid.UUID
	look chan struct{}
}

const (
	accessChannel = "mikao:access"
	// accessTimeout limits what telling Redis may add to an operation.
	accessTimeout = 500 * time.Millisecond
)

// everybody stands for all users.
var everybody = uuid.Nil()

func newAccess(client *redis.Client, log *slog.Logger) *access {
	return &access{redis: client, log: log, watchers: map[*accessWatcher]bool{}}
}

// watch returns a channel that has an element whenever the access of a user
// may have ended. stop must be called in the end. Whoever watches has to
// look once after this has returned.
func (a *access) watch(user uuid.UUID) (look <-chan struct{}, stop func()) {
	w := &accessWatcher{user, make(chan struct{}, 1)}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.watchers[w] = true
	if a.redis != nil && a.listening == nil {
		a.listening = a.redis.Subscribe(context.Background())
		go a.listen(a.listening)
	}
	return w.look, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.watchers, w)
		if len(a.watchers) == 0 && a.listening != nil {
			_ = a.listening.Close()
			a.listening = nil
		}
	}
}

// listen passes on what others say, until messages is closed.
func (a *access) listen(messages *redis.PubSub) {
	// If Redis is down, the package tries again by itself, as it does
	// whenever the connection is lost.
	_ = messages.Subscribe(context.Background(), accessChannel)
	for m := range messages.ChannelWithSubscriptions() {
		user := everybody
		// After each new connection, as messages can have been lost before.
		if m, ok := m.(*redis.Message); ok {
			var err error
			if user, err = uuid.Parse(m.Payload); err != nil {
				continue
			}
		}
		a.tell(user)
	}
}

// tell has those in this process look.
func (a *access) tell(user uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for w := range a.watchers {
		if user != everybody && user != w.user {
			continue
		}
		select {
		case w.look <- struct{}{}:
		default: // They have not looked since the last time.
		}
	}
}

// mayHaveEnded has everybody look, in all processes. It must be called
// after the change was committed.
func (a *access) mayHaveEnded(ctx context.Context, users ...uuid.UUID) {
	for _, user := range users {
		a.tell(user)
		if a.redis == nil || !a.breaker.Allow() {
			continue
		}
		// It is done, whether or not the caller is still there.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), accessTimeout)
		err := a.redis.Publish(ctx, accessChannel, user.String()).Err()
		cancel()
		if err == nil {
			a.breaker.Succeeded()
		} else if a.breaker.Failed() {
			a.log.Warn("redis is down, open streams of other processes notice later that access has ended", "error", err)
		}
	}
}

// endsAccess notes that the operation can end a session or the use of a
// connection of a user. The streams of the user are told once it is
// committed.
func (op *operation) endsAccess(user uuid.UUID) { op.ended = append(op.ended, user) }
