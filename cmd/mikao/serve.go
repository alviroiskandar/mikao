package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/netguard"
	"mikao/internal/redisconn"
	"mikao/internal/service"
	"mikao/internal/web"
	webassets "mikao/web"
)

func serveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the web server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(os.Getenv)
			if err != nil {
				return err
			}
			log := slog.New(slog.NewJSONHandler(cmd.ErrOrStderr(),
				&slog.HandlerOptions{Level: cfg.LogLevel}))
			guard, err := misskeyGuard(cfg, log)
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

			redis, err := redisconn.New(cfg.Redis, log)
			if err != nil {
				return err
			}
			if redis == nil {
				log.Warn("MIKAO_REDIS_URL is not set: a restart forgets failed logins, and profiles are not cached")
			} else {
				defer func() { _ = redis.Close() }()
			}

			// A wrong key file is noticed now and not by the users.
			svc := newService(cfg, pool, guard, redis, log, log)
			if err := svc.CheckEncryptionKeys(cmd.Context()); err != nil {
				var missing *service.MissingKeyError
				if errors.As(err, &missing) {
					err = fmt.Errorf(`%w; put them back, or give up what is lost with "mikao key abandon"`, err)
				}
				return err
			}

			defer cleanUp(cmd.Context(), svc, log)()

			// The web server does not wait for WebSockets when it ends, but
			// they use the database.
			defer svc.CloseStreams()
			defer context.AfterFunc(cmd.Context(), svc.CloseStreams)()

			handler, err := web.Handler(web.Options{
				Origin:          cfg.Origin,
				Service:         svc,
				Redis:           redis,
				TrustedProxies:  cfg.TrustedProxies,
				RendererURL:     cfg.RendererURL,
				PlainMediaHosts: guard.Exempt(),
				Assets:          webassets.Assets(),
				Log:             log,
			})
			if err != nil {
				return err
			}

			var lc net.ListenConfig
			ln, err := lc.Listen(cmd.Context(), "tcp", cfg.Listen)
			if err != nil {
				return fmt.Errorf("listen: %w", err)
			}
			defer runScheduler(cmd.Context(), svc, log)()
			return web.Serve(cmd.Context(), ln, handler, log)
		},
	}
}

// cleanUp removes what has expired from the database, now and every
// hour, until the function it returns is called.
func cleanUp(ctx context.Context, svc *service.Service, log *slog.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var running sync.WaitGroup
	running.Go(func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if err := svc.CleanUp(ctx); err != nil && ctx.Err() == nil {
				log.Error("clean-up failed", "error", err)
			}
			select {
			case <-tick.C:
			case <-ctx.Done():
				return
			}
		}
	})
	return func() {
		cancel()
		running.Wait()
	}
}

// schedulerInterval is how often mikao looks for scheduled posts that are
// due, and so how late they are at most if nothing is in the way.
const schedulerInterval = 5 * time.Second

// runScheduler sends scheduled posts until ctx ends or the function it
// returns is called, which waits for those that are being sent.
func runScheduler(ctx context.Context, svc *service.Service, log *slog.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var running sync.WaitGroup
	running.Go(func() { svc.RunScheduler(ctx, schedulerInterval, log) })
	return func() {
		cancel()
		running.Wait()
	}
}

// misskeyGuard returns the guard for connections to Misskey, and warns
// if the configuration weakens it.
func misskeyGuard(cfg config.Config, log *slog.Logger) (*netguard.Guard, error) {
	guard, err := newGuard(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.DevMisskeyHosts != "" {
		log.Warn("MIKAO_DEV_MISSKEY_HOSTS is set: these hosts may use plain HTTP and private addresses; for development only",
			"hosts", cfg.DevMisskeyHosts)
	}
	return guard, nil
}
