package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/config"
	"mikao/internal/secret"
	"mikao/internal/service"
)

func keyCommand() *cobra.Command {
	cmd := group("key", "Manage the keys that encrypt what is stored",
		keyCreateCommand(),
		keyAddCommand(),
		keyRotateCommand(),
		keyListCommand(),
		keyAbandonCommand(),
	)
	cmd.Long = `Manage the keys that encrypt the access tokens of all accounts and the
secrets of authenticator apps. They are in the file that MIKAO_KEY_FILE names,
outside the database.

To replace the key, run "mikao key add" and then "mikao key rotate". The
server may keep running. Then delete the line of the old key from the file,
unless you may restore a backup of the database from before.`
	addJSONFlag(cmd)
	return cmd
}

func keyCreateCommand() *cobra.Command {
	var ifMissing bool
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Make the key file, with one key",
		Long: "Make the key file, with one key. An existing file is never replaced. Only\n" +
			"the user who runs this can read it, so run it as the user of the server.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := config.KeyFile(os.Getenv)
			id, err := secret.CreateFile(path)
			if ifMissing && errors.Is(err, fs.ErrExist) {
				ids, err := secret.NewKeyring(path).KeyIDs()
				if err != nil {
					return err
				}
				return presentKeyID(cmd, ids[0], "the key file exists; its current key is "+ids[0])
			}
			if err != nil {
				return err
			}
			return presentKeyID(cmd, id, "created "+path+" with the key "+id)
		},
	}
	cmd.Flags().BoolVar(&ifMissing, "if-missing", false, "succeed if the file exists and is good")
	return cmd
}

func keyAddCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "add",
		Short: "Put a new key into the key file, for new values",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := config.KeyFile(os.Getenv)
			id, err := secret.AddKey(path)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), `Now run "mikao key rotate", so that the older keys are no longer needed.`)
			return presentKeyID(cmd, id, "added the key "+id+" to "+path)
		},
	}
}

func presentKeyID(cmd *cobra.Command, id, text string) error {
	return present(cmd, struct {
		ID string `json:"id"`
	}{id}, [][]string{{text}})
}

func keyRotateCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rotate",
		Short: "Encrypt everything with the first key in the key file",
		Long:  "Encrypt everything with the first key in the key file, and tell which keys\nare no longer used.",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			keys, err := s.RotateEncryptionKeys(cmd.Context(), s.actor)
			if err != nil {
				return err
			}
			// The rest is done, but whoever goes on as after a success could
			// delete a key that a backup or a copy still needs.
			for _, key := range keys {
				if keyState(key) == "missing" {
					return fmt.Errorf(`the key file lacks the key %s, so what needs it was left out; the rest is encrypted with the first key, and "mikao key list" shows all`, key.ID)
				}
			}
			for _, key := range keys {
				if keyState(key) == "unused" {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
						"The key %s is no longer used. Keep it as long as you may restore a backup of the database from before.\n", key.ID)
				}
			}
			return presentKeys(cmd, keys)
		}),
	}
}

func keyListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the keys by their ids, and how many connections and users need each",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			keys, err := s.ListEncryptionKeys(cmd.Context(), s.actor)
			if err != nil {
				return err
			}
			return presentKeys(cmd, keys)
		}),
	}
}

func keyAbandonCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "abandon <id>",
		Short: "Give up a key that is lost",
		Long: "Give up a key that the key file lacks and that is lost. The connections that\n" +
			"need it become invalid, until their owners supply new access tokens. Users\n" +
			"whose authenticator app needs it can only log in with a recovery code, or\n" +
			"after \"mikao user disable-totp\". It asks first; without a terminal it needs\n" +
			"--yes.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			err := confirmUnless(yes, cmd, "to give up the key",
				fmt.Sprintf("Give up the key %s and everything encrypted with it?", args[0]))
			if err != nil {
				return err
			}
			lost, err := s.AbandonEncryptionKey(cmd.Context(), s.actor, args[0])
			if err != nil {
				return fmt.Errorf("key %q: %w", args[0], err)
			}
			rows := [][]string{{fmt.Sprintf("%d connections need a new access token", lost.Connections)}}
			if lost.TOTPUsers > 0 {
				rows = append(rows, []string{fmt.Sprintf(
					`%d users need a recovery code to log in, or "mikao user disable-totp"`, lost.TOTPUsers)})
			}
			if lost.Apps > 0 {
				rows = append(rows, []string{fmt.Sprintf(
					"%d applications at Mastodon servers are forgotten; mikao cannot revoke the access tokens that they got", lost.Apps)})
			}
			return present(cmd, struct {
				ID          string `json:"id"`
				Connections int64  `json:"connections"`
				TOTPUsers   int64  `json:"totpUsers"`
				Apps        int64  `json:"applications"`
			}{args[0], lost.Connections, lost.TOTPUsers, lost.Apps}, rows)
		}),
	}
	addYesFlag(cmd, &yes)
	return cmd
}

func presentKeys(cmd *cobra.Command, keys []service.EncryptionKey) error {
	rows := [][]string{{"ID", "STATE", "CONNECTIONS", "TOTP USERS", "APPLICATIONS"}}
	list := make([]api.EncryptionKey, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, []string{
			key.ID, keyState(key), strconv.FormatInt(key.Connections, 10), strconv.FormatInt(key.TOTPUsers, 10),
			strconv.FormatInt(key.Apps, 10),
		})
		list = append(list, api.NewEncryptionKey(key))
	}
	return present(cmd, api.Page[api.EncryptionKey]{Items: list}, rows)
}

func keyState(key service.EncryptionKey) string {
	switch {
	case key.Current:
		return "current"
	case !key.InFile && key.Needed():
		return "missing"
	case !key.InFile:
		return "given up"
	case key.Connections > 0 || key.TOTPUsers > 0 || key.Apps > 0:
		return "in use"
	}
	return "unused"
}
