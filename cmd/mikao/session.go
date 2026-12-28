package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/cobra"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/redisconn"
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
		// The server must hear of it when a command changes something that
		// it has cached.
		quiet := slog.New(slog.DiscardHandler)
		redis, err := redisconn.New(cfg.Redis, quiet)
		if err != nil {
			return err
		}
		if redis != nil {
			defer func() { _ = redis.Close() }()
		}
		// Whoever follows something wants to know why nothing comes.
		ofStreams := slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), nil))
		svc := newService(cfg, pool, guard, redis, quiet, ofStreams)
		defer svc.CloseStreams() // They use the database.
		return run(cmd, session{svc, service.AsCommandLine(name)}, args)
	}
}

// moreOptions is empty in what "make build" and the images have; see
// mastodon.go.
var moreOptions []service.Option

func newService(cfg config.Config, pool *pgxpool.Pool, guard *netguard.Guard, client *redis.Client, log, ofStreams *slog.Logger) *service.Service {
	return service.New(pool, password.Default(), append([]service.Option{
		service.WithMisskey(guard, secret.NewKeyring(cfg.KeyFile)),
		service.WithCache(client, log),
		service.WithRedis(client, log),
		service.WithStreams(ofStreams, service.DefaultStreamTimes),
	}, moreOptions...)...)
}

// newGuard returns the guard for connections to Misskey.
func newGuard(cfg config.Config) (*netguard.Guard, error) {
	guard, err := netguard.New(cfg.DevMisskeyHosts)
	if err != nil {
		return nil, fmt.Errorf("MIKAO_DEV_MISSKEY_HOSTS: %w", err)
	}
	if p := cfg.MisskeyProxy; p.Address != "" {
		err := guard.UseProxy(netguard.Proxy{Address: p.Address, Username: p.Username, Password: p.Password.Reveal(), Hosts: p.Hosts})
		if err != nil {
			return nil, fmt.Errorf("MIKAO_MISSKEY_PROXY_HOSTS: %w", err)
		}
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
