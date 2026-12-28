package main

import (
	"context"
	"fmt"
	"os"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// session is what a command works with: the operations, and the actor to
// call them as.
type session struct {
	*service.Service
	actor service.Actor
}

// withService makes a command's RunE of a function that uses the service.
func withService(run func(cmd *cobra.Command, s session, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		name, err := currentOSUser()
		if err != nil {
			return err
		}
		cfg, err := config.Load(os.Getenv)
		if err != nil {
			return err
		}
		guard, err := newGuard(cfg)
		if err != nil {
			return err
		}
		pool, err := db.Open(cmd.Context(), cfg.Database)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := db.CheckSchema(cmd.Context(), pool); err != nil {
			return err
		}
		return run(cmd, session{newService(cfg, pool, guard), service.AsCommandLine(name)}, args)
	}
}

func newService(cfg config.Config, pool *pgxpool.Pool, guard *netguard.Guard) *service.Service {
	return service.New(pool, password.Default(),
		service.WithMisskey(guard, secret.NewKeyring(cfg.KeyFile)))
}

// newGuard returns the guard for connections to Misskey.
func newGuard(cfg config.Config) (*netguard.Guard, error) {
	guard, err := netguard.New(cfg.DevMisskeyHosts)
	if err != nil {
		return nil, fmt.Errorf("MIKAO_DEV_MISSKEY_HOSTS: %w", err)
	}
	return guard, nil
}

// findUser returns the user an argument names, by name or id.
func (s session) findUser(ctx context.Context, nameOrID string) (user service.User, err error) {
	// An id without hyphens could be a name. With them it is longer
	// than any name.
	id, parseErr := uuid.Parse(nameOrID)
	if parseErr == nil && len(nameOrID) == len(id.String()) {
		user, err = s.GetUser(ctx, s.actor, id)
	} else {
		user, err = s.FindUser(ctx, s.actor, nameOrID)
	}
	if err != nil {
		return service.User{}, fmt.Errorf("user %q: %w", nameOrID, err)
	}
	return user, nil
}
