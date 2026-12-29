// Package service holds every operation of mikao. The web server and the
// command line both call it; it decides what is allowed and writes the
// audit log.
//
// An operation takes the actor first. It checks its input, does what
// takes long, such as hashing a password, and only then begins its
// transaction with read, change or changeUsers. These find out who acts
// and in which role, from the database and not from the caller.
// Everything it decides and writes, the audit entry included, happens in
// there. Before hashing it only looks whether the actor will be refused.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"mikao/internal/authz"
	"mikao/internal/cache"
	"mikao/internal/db"
	"mikao/internal/limiter"
	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
)

// Service runs the operations. It is safe for concurrent use.
type Service struct {
	pool      *pgxpool.Pool
	passwords *password.Hasher
	guard     *netguard.Guard
	keys      *secret.Keyring
	calls     *limiter.PerUser // see clientFor
	waiting   *limiter.PerUser // see waitingOut
	counting  *limiter.PerUser // see activeAccount.unread
	uploads   *limiter.PerUser

	// What Misskey answered; see activeAccount.
	answers *cache.Connections
	metas   *cache.Servers[misskey.Meta]
	emojis  *cache.Servers[emojiList]
	// parameters are what servers take with a new note.
	parameters *cache.Servers[misskey.NoteParameters]
	// Of Mastodon servers.
	instances      *cache.Servers[mastodon.Instance]
	mastodonEmojis *cache.Servers[emojiList]

	access  *access
	streams *streams

	now func() time.Time // for the codes of the second login step
}

// Option is something New can do without.
type Option func(*Service)

// WithMisskey gives a Service what it needs to connect Misskey accounts:
// how to reach servers, and the keys for the stored access tokens.
func WithMisskey(guard *netguard.Guard, keys *secret.Keyring) Option {
	return func(s *Service) { s.guard, s.keys = guard, keys }
}

// WithCache has a Service keep answers of Misskey in Redis. client may be
// nil. Problems of the cache are only logged.
func WithCache(client *redis.Client, log *slog.Logger) Option {
	return func(s *Service) {
		s.answers = cache.NewConnections(client, log)
		calls := cache.NewCalls(serverCallsPerUser, serverCalls)
		s.metas = cache.NewServers("meta", metaLimits, calls, log, s.loadMeta, metaSize)
		s.instances = cache.NewServers("instance", metaLimits, calls, log, s.loadInstance, instanceSize)
		s.emojis = cache.NewServers("emojis", emojiLimits, calls, log, s.loadEmojis, emojiSize)
		s.mastodonEmojis = cache.NewServers("emojis", mastodonEmojiLimits, calls, log, s.loadMastodonEmojis, emojiSize)
		s.parameters = cache.NewServers("parameters", metaLimits, calls, log, s.loadParameters, func(misskey.NoteParameters) int { return 0 })
	}
}

// WithRedis has a Service tell other processes through Redis when somebody
// loses access to what a stream may show, and hear of it from them. client
// may be nil.
func WithRedis(client *redis.Client, log *slog.Logger) Option {
	return func(s *Service) { s.access = newAccess(client, log) }
}

// WithClock has a Service take the time from now, for tests of what depends
// on it. Whatever expires goes by the clock of the database.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

// New returns a Service on a migrated database. Without WithMisskey, it
// refuses what needs an access token.
func New(pool *pgxpool.Pool, passwords *password.Hasher, options ...Option) *Service {
	s := &Service{
		pool: pool, passwords: passwords, keys: secret.NewKeyring(""),
		calls: limiter.NewPerUser(callsPerUser), waiting: limiter.NewPerUser(waitingPerConnection),
		counting: limiter.NewPerUser(countsPerUser), uploads: limiter.NewPerUser(uploadsPerUser), now: time.Now,
	}
	WithCache(nil, slog.New(slog.DiscardHandler))(s)
	WithRedis(nil, slog.New(slog.DiscardHandler))(s)
	WithStreams(slog.New(slog.DiscardHandler), DefaultStreamTimes)(s)
	for _, option := range options {
		option(s)
	}
	return s
}

// ActorKind says what sort of party acts. The scheduler is none of its own:
// it acts as the owner of each post, so it may do nothing that they may not.
type ActorKind string

// The kinds of actors, as the audit log stores them.
const (
	KindUser        ActorKind = "user"
	KindCommandLine ActorKind = "command_line"
)

// Actor is the party that asks for an operation. It carries no role, so
// that nobody can rely on one that has changed since. The zero value may
// do nothing.
type Actor struct {
	kind   ActorKind
	userID uuid.UUID
	osUser string
}

// AsUser returns the actor for a logged-in user.
func AsUser(id uuid.UUID) Actor { return Actor{kind: KindUser, userID: id} }

// AsCommandLine returns the actor for the command line, used by the
// named user of the operating system. It may do what a superadmin may.
func AsCommandLine(osUser string) Actor {
	return Actor{kind: KindCommandLine, osUser: osUser}
}

func (a Actor) isUser(id uuid.UUID) bool { return a.kind == KindUser && a.userID == id }

// operation is one operation in its transaction.
type operation struct {
	*db.Queries
	actor Actor
	name  string      // of the actor
	role  authz.Role  // of the actor, as of this transaction
	ended []uuid.UUID // see endsAccess
}

func (op *operation) allowed(action authz.Action, subject authz.Role) bool {
	return authz.Allowed(op.role, action, subject)
}

// read runs an operation that changes nothing.
func (s *Service) read(ctx context.Context, actor Actor, run func(*operation) error) error {
	return s.transaction(ctx, pgx.ReadOnly, func(q *db.Queries) error {
		return identified(ctx, q, actor, q.GetUser, run)
	})
}

// change runs an operation that changes something other than users. The
// acting user is not disabled, demoted or deleted before it ends.
func (s *Service) change(ctx context.Context, actor Actor, run func(*operation) error) error {
	return s.telling(ctx, run, func(run func(*operation) error) error {
		return s.transaction(ctx, pgx.ReadWrite, func(q *db.Queries) error {
			return identified(ctx, q, actor, q.GetUserForShare, run)
		})
	})
}

// changeUsers runs an operation that changes users. Only one runs at a
// time, from before it reads the actor until it is committed. So two
// superadmins cannot remove each other, and what one operation has read
// is still true when it writes.
func (s *Service) changeUsers(ctx context.Context, actor Actor, run func(*operation) error) error {
	return s.telling(ctx, run, func(run func(*operation) error) error {
		return s.transaction(ctx, pgx.ReadWrite, func(q *db.Queries) error {
			if err := q.LockUsers(ctx); err != nil {
				return fmt.Errorf("lock the users: %w", err)
			}
			return identified(ctx, q, actor, q.GetUser, run)
		})
	})
}

// telling has transact run an operation and commit it. Then it tells the
// streams of those whose access the operation can have ended.
func (s *Service) telling(ctx context.Context, run func(*operation) error, transact func(func(*operation) error) error) error {
	var ended []uuid.UUID
	err := transact(func(op *operation) error {
		err := run(op)
		ended = op.ended
		return err
	})
	if err == nil {
		s.access.mayHaveEnded(ctx, ended...)
	}
	return err
}

func (s *Service) transaction(ctx context.Context, mode pgx.TxAccessMode, run func(*db.Queries) error) error {
	// Each statement must see what was committed while it waited for a
	// lock, whatever the server's default is.
	options := pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: mode}
	return pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		return run(db.New(tx))
	})
}

// identified runs an operation once it knows the actor's name and role.
func identified(ctx context.Context, q *db.Queries, actor Actor, getUser func(context.Context, uuid.UUID) (db.User, error), run func(*operation) error) error {
	op := &operation{Queries: q, actor: actor}
	switch actor.kind {
	case KindUser:
		user, err := getUser(ctx, actor.userID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && user.Disabled {
			return ErrNotAllowed
		}
		if err != nil {
			return fmt.Errorf("read the acting user: %w", err)
		}
		op.name, op.role = user.Name, user.Role
	case KindCommandLine:
		if actor.osUser == "" {
			return errors.New("the command line's actor has no operating system user")
		}
		op.name, op.role = actor.osUser, authz.Superadmin
	default:
		return ErrNotAllowed
	}
	return run(op)
}
