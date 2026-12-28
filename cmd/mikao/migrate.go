package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"mikao/internal/config"
	"mikao/internal/db"
)

func migrateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Update the database schema",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(os.Getenv)
			if err != nil {
				return err
			}
			pool, err := db.Open(cmd.Context(), cfg.Database)
			if err != nil {
				return err
			}
			defer pool.Close()

			applied, err := db.Migrate(cmd.Context(), pool)
			out := cmd.OutOrStdout()
			for _, name := range applied {
				_, _ = fmt.Fprintln(out, "applied", name)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, "the database schema is up to date")
			return err
		},
	}
}
