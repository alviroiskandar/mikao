package main

import (
	"fmt"
	"log/slog"
	"net"
	"os"

	"github.com/spf13/cobra"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/netguard"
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
			// Nothing connects to Misskey yet. This finds a mistake in
			// the setting at the start and not at the first connection.
			if _, err := misskeyGuard(cfg, log); err != nil {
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
	guard, err := netguard.New(cfg.DevMisskeyHosts)
	if err != nil {
		return nil, fmt.Errorf("MIKAO_DEV_MISSKEY_HOSTS: %w", err)
	}
	if cfg.DevMisskeyHosts != "" {
		log.Warn("MIKAO_DEV_MISSKEY_HOSTS is set: these hosts may use plain HTTP and private addresses; for development only",
			"hosts", cfg.DevMisskeyHosts)
	}
	return guard, nil
}
