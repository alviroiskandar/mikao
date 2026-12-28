package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"uuid"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/service"
)

func bootstrapCommand() *cobra.Command {
	var password newPassword
	cmd := &cobra.Command{
		Use:   "bootstrap <name>",
		Short: "Create the first superadmin",
		Long:  "Create the first superadmin. This is refused once there is one.\n\n" + passwordHelp,
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			return password.set(cmd, args[0], func(secret config.Secret) (service.User, error) {
				return s.Bootstrap(cmd.Context(), s.actor, args[0], secret)
			})
		}),
	}
	password.addFlag(cmd)
	addJSONFlag(cmd)
	return cmd
}

func userCommand() *cobra.Command {
	cmd := group("user", "Manage users",
		userListCommand(),
		userShowCommand(),
		userCreateCommand(),
		userRenameCommand(),
		changeUserCommand("disable <user>", "Keep a user from logging in and end their sessions", (*service.Service).DisableUser),
		changeUserCommand("enable <user>", "Let a disabled user log in again", (*service.Service).EnableUser),
		userDeleteCommand(),
		userSetRoleCommand(),
		userResetPasswordCommand(),
		changeUserCommand("disable-totp <user>", "Turn the second login step of a user off and end their sessions", (*service.Service).DisableTOTP),
	)
	cmd.Long = "Manage users. <user> is the name of a user or their id."
	addJSONFlag(cmd)
	return cmd
}

func userListCommand() *cobra.Command {
	var request service.PageRequest
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the users by name",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			page, err := s.ListUsers(cmd.Context(), s.actor, request)
			if err != nil {
				return err
			}
			rows := [][]string{{"NAME", "ROLE", "STATE", "TOTP", "CREATED", "ID"}}
			for _, user := range page.Items {
				rows = append(rows, []string{
					user.Name, string(user.Role), userState(user), onOrOff(user.TOTP), formatTime(user.CreatedAt), user.ID.String(),
				})
			}
			return presentPage(cmd, api.NewPage(page, api.NewUser), rows, page.Next)
		}),
	}
	addPageFlags(cmd, &request)
	return cmd
}

func userShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <user>",
		Short: "Show a user",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			user, err := s.findUser(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return presentUser(cmd, user, "")
		}),
	}
}

func userCreateCommand() *cobra.Command {
	var password newPassword
	var role string
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a user",
		Long:  "Create a user.\n\n" + passwordHelp,
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			role, err := parseRole(role)
			if err != nil {
				return err
			}
			return password.set(cmd, args[0], func(secret config.Secret) (service.User, error) {
				return s.CreateUser(cmd.Context(), s.actor, args[0], role, secret)
			})
		}),
	}
	cmd.Flags().StringVar(&role, "role", string(authz.User), "user, admin or superadmin")
	password.addFlag(cmd)
	return cmd
}

func userRenameCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <user> <new-name>",
		Short: "Give a user another name",
		Args:  cobra.ExactArgs(2),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			user, err := s.findUser(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			user, err = s.RenameUser(cmd.Context(), s.actor, user.ID, args[1])
			if err != nil {
				return err
			}
			return presentUser(cmd, user, "")
		}),
	}
}

func userSetRoleCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set-role <user> <role>",
		Short: "Give a user another role and end their sessions",
		Long:  "Give a user another role and end their sessions. <role> is user, admin or superadmin.",
		Args:  cobra.ExactArgs(2),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			role, err := parseRole(args[1])
			if err != nil {
				return err
			}
			user, err := s.findUser(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			user, err = s.ChangeRole(cmd.Context(), s.actor, user.ID, role)
			if err != nil {
				return err
			}
			return presentUser(cmd, user, "")
		}),
	}
}

func userResetPasswordCommand() *cobra.Command {
	var password newPassword
	cmd := &cobra.Command{
		Use:   "reset-password <user>",
		Short: "Give a user another password and end their sessions",
		Long:  "Give a user another password and end their sessions.\n\n" + passwordHelp,
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			user, err := s.findUser(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return password.set(cmd, user.Name, func(secret config.Secret) (service.User, error) {
				return s.ResetPassword(cmd.Context(), s.actor, user.ID, secret)
			})
		}),
	}
	password.addFlag(cmd)
	return cmd
}

func userDeleteCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <user>",
		Short: "Delete a user for good",
		Long: "Delete a user for good, with their Misskey connections, whose keys are\n" +
			"revoked, and their scheduled posts. It asks first; without a terminal it needs --yes.\n" +
			"Some servers do not let mikao revoke keys. These stay valid until their user\n" +
			"deletes them there.\n" +
			"With --json it prints the user that is gone, and in unrevokedAccounts the\n" +
			"accounts whose key may still be valid, if there are any.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			user, err := s.findUser(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			err = confirmUnless(yes, cmd, "to delete the user",
				fmt.Sprintf("Access tokens that a server does not let mikao revoke stay valid until they are deleted there. "+
					"Delete %s (role %s, id %s) for good?", user.Name, user.Role, user.ID))
			if err != nil {
				return err
			}
			results, err := s.DeleteUser(cmd.Context(), s.actor, user.ID)
			if err != nil {
				return err
			}
			return present(cmd, struct {
				api.User
				Unrevoked []string `json:"unrevokedAccounts,omitempty"`
			}{api.NewUser(user), warnUnrevoked(cmd, results...)}, [][]string{{"deleted " + user.Name}})
		}),
	}
	addYesFlag(cmd, &yes)
	return cmd
}

// changeUserCommand returns a command that does something to a user and
// needs nothing else.
func changeUserCommand(use, short string, change func(*service.Service, context.Context, service.Actor, uuid.UUID) (service.User, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			user, err := s.findUser(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			user, err = change(s.Service, cmd.Context(), s.actor, user.ID)
			if err != nil {
				return err
			}
			return presentUser(cmd, user, "")
		}),
	}
}

func parseRole(s string) (authz.Role, error) {
	if role := authz.Role(s); role.Valid() {
		return role, nil
	}
	return "", usageError(fmt.Sprintf("%q is no role; use user, admin or superadmin", s))
}

const passwordHelp = `The password is asked for on the terminal, or read from standard input if
that is no terminal. --generate-password makes one and prints it once.`

// newPassword is where a command gets a new password from.
type newPassword struct{ generate bool }

func (p *newPassword) addFlag(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&p.generate, "generate-password", false, "make a random password and print it")
}

// set gets the password for the named user, runs the operation with it
// and prints the user, with the password if it was generated.
func (p *newPassword) set(cmd *cobra.Command, name string, operation func(config.Secret) (service.User, error)) error {
	if p.generate {
		text := rand.Text()
		user, err := operation(config.NewSecret(text))
		if err != nil {
			return err
		}
		return presentUser(cmd, user, text)
	}
	secret, err := readNewSecret(cmd, "password for "+name)
	if err != nil {
		return err
	}
	user, err := operation(secret)
	if err != nil {
		return err
	}
	return presentUser(cmd, user, "")
}

// presentUser prints a user, and their password if it was generated.
func presentUser(cmd *cobra.Command, user service.User, generated string) error {
	rows := [][]string{
		{"Name:", user.Name},
		{"Role:", string(user.Role)},
		{"State:", userState(user)},
		{"TOTP:", onOrOff(user.TOTP)},
		{"Created:", formatTime(user.CreatedAt)},
		{"ID:", user.ID.String()},
	}
	if generated != "" {
		rows = append(rows, []string{"Password:", generated})
	}
	return present(cmd, api.NewUserWithPassword(user, generated), rows)
}

func userState(user service.User) string {
	if user.Disabled {
		return "disabled"
	}
	return "enabled"
}

func onOrOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
