package main

import (
	"fmt"
	"log/slog"
	"net"
	"os"

	"github.com/spf13/cobra"

	"mikao/internal/config"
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
