package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"

	"github.com/spf13/cobra"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/netguard"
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

			// A wrong key file is noticed now and not by the users.
			if err := newService(cfg, pool, guard).CheckEncryptionKeys(cmd.Context()); err != nil {
				var missing *service.MissingKeyError
				if errors.As(err, &missing) {
					err = fmt.Errorf(`%w; put them back, or give up what is lost with "mikao key abandon"`, err)
				}
				return err
			}

			handler, err := web.Handler(web.Options{
				Origin:      cfg.Origin,
				RendererURL: cfg.RendererURL,
				Assets:      webassets.Assets(),
				Log:         log,
			})
			if err != nil {
				return err
			}

			var lc net.ListenConfig
			ln, err := lc.Listen(cmd.Context(), "tcp", cfg.Listen)
			if err != nil {
				return fmt.Errorf("listen: %w", err)
			}
			return web.Serve(cmd.Context(), ln, handler, log)
		},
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
