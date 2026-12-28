package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/spf13/cobra"

	"mikao/internal/config"
)

// healthTimeout is far above what the answer takes, so that only a server
// that is stuck exceeds it.
const healthTimeout = 3 * time.Second

// healthcheckCommand asks a running server from beside it. The image has
// neither a shell nor another program that could.
func healthcheckCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "healthcheck",
		Short: "Ask the web server at MIKAO_LISTEN whether it answers",
		Long: "Ask the web server at MIKAO_LISTEN whether it answers, for the health check\n" +
			"of a container. It tells nothing about PostgreSQL, Redis or the renderer.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return checkHealth(cmd.Context(), config.Listen(os.Getenv))
		},
	}
}

func checkHealth(ctx context.Context, listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("MIKAO_LISTEN: %w", err)
	}
	// A server that listens on every address does so on this one.
	if address, err := netip.ParseAddr(host); host == "" || err == nil && address.IsUnspecified() {
		host = "localhost"
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return err
	}
	// Its own transport, which takes no proxy from the environment.
	transport := &http.Transport{DisableKeepAlives: true}
	res, err := transport.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("the server does not answer: %w", err)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<10))
	if err := errors.Join(err, res.Body.Close()); err != nil {
		return fmt.Errorf("the server does not answer: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the server answered %s", res.Status)
	}
	return nil
}
