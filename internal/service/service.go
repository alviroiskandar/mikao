// Package service holds every operation of mikao. The web server and the
// command line both call it; it decides what is allowed and writes the
// audit log.
//
// An operation takes the actor first. It checks its input, does what
// takes long, such as hashing a password, and only then begins its
// transaction with read or changeUsers. These find out who acts and in
// which role, from the database and not from the caller. Everything it
// decides and writes, the audit entry included, happens in there.
//
// An operation that writes something other than users fits neither. It
// needs a transaction that reads the acting user FOR SHARE, so that they
// are not disabled or demoted before it ends. The first such operation
// adds it.
package service

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/authz"
	"mikao/internal/db"
	"mikao/internal/password"
)

// Service runs the operations. It is safe for concurrent use.
type Service struct {
	pool      *pgxpool.Pool
	passwords *password.Hasher
}

// New returns a Service on a migrated database.
func New(pool *pgxpool.Pool, passwords *password.Hasher) *Service {
	return &Service{pool: pool, passwords: passwords}
}

// ActorKind says what sort of party acts. The scheduler will be another.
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
	name  string     // of the actor
	role  authz.Role // of the actor, as of this transaction
}

func (op *operation) allowed(action authz.Action, subject authz.Role) bool {
	return authz.Allowed(op.role, action, subject)
}

// read runs an operation that changes nothing.
func (s *Service) read(ctx context.Context, actor Actor, run func(*operation) error) error {
	return s.transaction(ctx, actor, pgx.ReadOnly, run)
}

// changeUsers runs an operation that changes users. Only one runs at a
// time, from before it reads the actor until it is committed. So two
// superadmins cannot remove each other, and what one operation has read
// is still true when it writes.
func (s *Service) changeUsers(ctx context.Context, actor Actor, run func(*operation) error) error {
	return s.transaction(ctx, actor, pgx.ReadWrite, run)
}

func (s *Service) transaction(ctx context.Context, actor Actor, mode pgx.TxAccessMode, run func(*operation) error) error {
	// Each statement must see what was committed while it waited for
	// the lock, whatever the server's default is.
	options := pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: mode}
	return pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		op := &operation{Queries: db.New(tx), actor: actor}
		if mode == pgx.ReadWrite {
			if err := op.LockUsers(ctx); err != nil {
				return fmt.Errorf("lock the users: %w", err)
			}
		}
		if err := op.identify(ctx); err != nil {
			return err
		}
		return run(op)
	})
}

// identify fills in the actor's name and role.
func (op *operation) identify(ctx context.Context) error {
	switch op.actor.kind {
	case KindUser:
		user, err := op.GetUser(ctx, op.actor.userID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && user.Disabled {
			return ErrNotAllowed
		}
		if err != nil {
			return fmt.Errorf("read the acting user: %w", err)
		}
		op.name, op.role = user.Name, user.Role
		return nil
	case KindCommandLine:
		if op.actor.osUser == "" {
			return errors.New("the command line's actor has no operating system user")
		}
		op.name, op.role = op.actor.osUser, authz.Superadmin
		return nil
	}
	return ErrNotAllowed
}
