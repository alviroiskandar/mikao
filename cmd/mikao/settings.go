package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/service"
)

func settingsCommand() *cobra.Command {
	cmd := group("settings", "Read and change system settings",
		settingsListCommand(),
		settingsGetCommand(),
		settingsSetCommand(),
		settingsResetCommand(),
	)
	cmd.Long = "Read and change system settings. A running server applies a change at once."
	addJSONFlag(cmd)
	return cmd
}

func settingsListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the settings with their values",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			settings, err := s.ListSettings(cmd.Context(), s.actor)
			if err != nil {
				return err
			}
			rows := [][]string{{"NAME", "VALUE", "DEFAULT"}}
			for _, setting := range settings {
				rows = append(rows, []string{setting.Name, setting.Value, setting.Default})
			}
			return present(cmd, api.NewSettings(settings), rows)
		}),
	}
}

func settingsGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get <setting>",
		Short: "Show a setting and what it is for",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			setting, err := s.GetSetting(cmd.Context(), s.actor, args[0])
			if err != nil {
				return settingError(args[0], err)
			}
			return present(cmd, api.NewSetting(setting), [][]string{
				{"Name:", setting.Name},
				{"Value:", setting.Value},
				{"Default:", setting.Default},
				{"About:", setting.Description},
			})
		}),
	}
}

func settingsSetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set <setting> <value>...",
		Short: "Change a setting",
		Long: "Change a setting, and show the value it had before. A list of servers is\n" +
			"replaced as a whole: name all of them, as host names or URLs, or \"" + service.AnyServer + "\".",
		Example: "  mikao settings set allowed-servers misskey.example.com misskey.example.net\n" +
			"  mikao settings set new-connections false",
		Args: cobra.MinimumNArgs(2),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			// Whoever types the command has not seen the current value,
			// so there is none to compare it with.
			change, err := s.ChangeSetting(cmd.Context(), s.actor, args[0], strings.Join(args[1:], " "), nil)
			if err != nil {
				return settingError(args[0], err)
			}
			return presentChange(cmd, change)
		}),
	}
}

func settingsResetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reset <setting>",
		Short: "Give a setting its default",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			change, err := s.ResetSetting(cmd.Context(), s.actor, args[0])
			if err != nil {
				return settingError(args[0], err)
			}
			return presentChange(cmd, change)
		}),
	}
}

func presentChange(cmd *cobra.Command, change service.SettingChange) error {
	before := change.Previous
	if before == "" {
		before = "(not readable)"
	}
	return present(cmd, api.NewSettingChange(change), [][]string{
		{"Name:", change.Name},
		{"Value:", change.Value},
		{"Before:", before},
	})
}

func settingError(name string, err error) error {
	return fmt.Errorf("setting %q: %w", name, err)
}
