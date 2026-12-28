// Command adduser creates a user for the browser tests, in the database
// that the environment names. The password comes from standard input.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/password"
	"mikao/internal/service"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "adduser:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: adduser name <password")
	}
	secret, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()
	_, err = service.New(pool, password.Default()).CreateUser(ctx,
		service.AsCommandLine("test"), args[0], authz.User, config.NewSecret(string(secret)))
	return err
}
