package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

func accountCommand() *cobra.Command {
	var owner string
	cmd := group("account", "Manage the connected accounts",
		accountListCommand(&owner),
		accountShowCommand(&owner),
		accountAddCommand(&owner),
		accountCheckCommand(&owner),
		accountSetKeyCommand(&owner),
		changeAccountCommand(&owner, "disable <account>", "Keep a connection from being used, also by its owner", (*service.Service).DisableConnection),
		changeAccountCommand(&owner, "enable <account>", "Let a disabled connection be used again", (*service.Service).EnableConnection),
		accountRemoveCommand(&owner),
	)
	cmd.Long = `Manage the accounts that users have connected. <account> is
<username>@<host>, with --owner if several users have connected it, or the
id of the connection.`
	cmd.PersistentFlags().StringVar(&owner, "owner", "", "the user whose connection it is, by name or id")
	addJSONFlag(cmd)
	return cmd
}

var accessTokenHelp = `The access token is asked for on the terminal, or read from standard input if
that is no terminal. Its user makes it in the settings of Misskey, under Service
integration, with these permissions:

` + permissionList(misskey.Permissions) + `

Without read:account, mikao refuses it. Without another one, what needs that
does not work.

A Mastodon server needs none. The command prints the address of a page of the
server on which the user approves mikao, and asks for the code that it shows.`

// permissionList returns the permissions in indented lines.
func permissionList(permissions []misskey.Permission) string {
	var lines []string
	for few := range slices.Chunk(permissions, 3) {
		line := " "
		for _, p := range few {
			line += " " + string(p)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// mastodonHelp explains what the server's page asks for.
const mastodonHelp = `With accounts on Mastodon servers, mikao can read, follow and show notifications,
but not post so far. The server's page asks for write access to posts all the
same: marking notifications as read belongs to that there.`

// findOwner returns the id of the user that --owner names, or nil.
func (s session) findOwner(ctx context.Context, owner string) (*uuid.UUID, error) {
	if owner == "" {
		return nil, nil
	}
	user, err := s.findUser(ctx, owner)
	if err != nil {
		return nil, err
	}
	return &user.ID, nil
}

// findConnection returns the connection an argument names, by address or
// id.
func (s session) findConnection(ctx context.Context, account, owner string) (service.Connection, error) {
	ownerID, err := s.findOwner(ctx, owner)
	if err != nil {
		return service.Connection{}, err
	}
	var c service.Connection
	if id, parseErr := uuid.Parse(account); parseErr == nil {
		c, err = s.GetConnection(ctx, s.actor, id)
		if err == nil && ownerID != nil && c.OwnerID != *ownerID {
			err = service.ErrNotFound
		}
	} else {
		c, err = s.FindConnection(ctx, s.actor, account, ownerID)
	}
	if err != nil {
		return service.Connection{}, fmt.Errorf("account %q: %w", account, err)
	}
	return c, nil
}

func accountListCommand(owner *string) *cobra.Command {
	var request service.PageRequest
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the connections, the oldest first",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			ownerID, err := s.findOwner(cmd.Context(), *owner)
			if err != nil {
				return err
			}
			page, err := s.ListConnections(cmd.Context(), s.actor, ownerID, request)
			if err != nil {
				return err
			}
			rows := [][]string{{"OWNER", "ACCOUNT", "STATE", "CHECKED", "ID"}}
			for _, c := range page.Items {
				rows = append(rows, []string{
					c.OwnerName, c.Address(), connectionState(c), formatTime(c.CheckedAt), c.ID.String(),
				})
			}
			return presentPage(cmd, api.NewPage(page, api.NewConnection), rows, page.Next)
		}),
	}
	addPageFlags(cmd, &request)
	return cmd
}

func accountShowCommand(owner *string) *cobra.Command {
	return &cobra.Command{
		Use:   "show <account>",
		Short: "Show a connection as it was last checked",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := s.findConnection(cmd.Context(), args[0], *owner)
			if err != nil {
				return err
			}
			return presentConnection(cmd, c)
		}),
	}
}

func accountAddCommand(owner *string) *cobra.Command {
	return &cobra.Command{
		Use:   "add <server> --owner <user>",
		Short: "Connect an account to a user",
		Long: "Connect the account that an access token belongs to. <server> is a host name\n" +
			"or a URL: that of the web pages of the server, which can be another one than in\n" +
			"the names of its users. The command says beforehand if the server does not let\n" +
			"mikao revoke the token later.\n\n" + accessTokenHelp + "\n\n" +
			mastodonHelp,
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			ownerID, err := s.findOwner(cmd.Context(), *owner)
			if err != nil {
				return err
			}
			if ownerID == nil {
				return usageError("whose account is it? Name the user with --owner")
			}
			found, err := s.CheckNewServer(cmd.Context(), s.actor, *ownerID, args[0])
			if err != nil {
				return err
			}
			warnKeyEnd(cmd, found.KeyEnd)
			if found.Software == service.SoftwareMastodon {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), mastodonHelp)
				result, err := s.approveByCode(cmd, func() (service.CodeApproval, error) {
					return s.BeginByCode(cmd.Context(), s.actor, *ownerID, args[0])
				})
				if err != nil {
					return err
				}
				return presentConnection(cmd, result.Connection)
			}
			key, err := readNewSecret(cmd, "access token for "+args[0])
			if err != nil {
				return err
			}
			c, err := s.Connect(cmd.Context(), s.actor, *ownerID, args[0], key)
			if err != nil {
				return err
			}
			return presentConnection(cmd, c)
		}),
	}
}

// approveByCode has somebody approve mikao on the page of a server, which
// shows a code, and connects the account with that.
func (s session) approveByCode(cmd *cobra.Command, begin func() (service.CodeApproval, error)) (service.Revocation, error) {
	approval, err := begin()
	if err != nil {
		return service.Revocation{}, err
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Open this page in a browser, log in as the account and approve mikao:\n\n  %s\n\n"+
		"The server then shows a code, which is good for ten minutes.\n", escape(approval.URL, ""))
	code, err := readSecret(cmd, "code")
	if err != nil {
		return service.Revocation{}, err
	}
	return s.CompleteByCode(cmd.Context(), s.actor, approval, code)
}

func accountCheckCommand(owner *string) *cobra.Command {
	cmd := changeAccountCommand(owner, "check <account>", "Ask the server about the account and what its key allows", (*service.Service).CheckConnection)
	cmd.Long = "Ask the server about the account and what its key allows. If the server\n" +
		"refuses the key, the state is invalid afterwards; the exit code is still 0."
	return cmd
}

func accountSetKeyCommand(owner *string) *cobra.Command {
	return &cobra.Command{
		Use:   "set-key <account>",
		Short: "Give a connection another access token",
		Long: "Give a connection another access token of the same account. The old one is\n" +
			"revoked if the server allows that. Otherwise it stays valid until its user\n" +
			"deletes it there. With --json, oldKeyRevoked tells whether it was revoked.\n\n" + accessTokenHelp,
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := s.findConnection(cmd.Context(), args[0], *owner)
			if err != nil {
				return err
			}
			end, err := s.ConnectionKeyEnd(cmd.Context(), s.actor, c.ID)
			if err != nil {
				return err
			}
			warnKeyEnd(cmd, end)
			if c.Software == service.SoftwareMastodon {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), mastodonHelp)
				result, err := s.approveByCode(cmd, func() (service.CodeApproval, error) {
					return s.BeginByCodeAgain(cmd.Context(), s.actor, c.ID)
				})
				if err != nil {
					return err
				}
				warnUnrevoked(cmd, result)
				return present(cmd, api.NewReplacedKey(result), connectionRows(result.Connection))
			}
			key, err := readNewSecret(cmd, "access token for "+c.Address())
			if err != nil {
				return err
			}
			result, err := s.ReplaceKey(cmd.Context(), s.actor, c.ID, key)
			if err != nil {
				return err
			}
			warnUnrevoked(cmd, result)
			return present(cmd, api.NewReplacedKey(result), connectionRows(result.Connection))
		}),
	}
}

func accountRemoveCommand(owner *string) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "remove <account>",
		Short: "Remove a connection and revoke its key",
		Long: "Remove a connection and revoke its key on the server. Its scheduled posts\n" +
			"are deleted and never sent. The connection is removed even if the key cannot be\n" +
			"revoked, which some servers do not allow. The key then stays valid until its\n" +
			"user deletes it there. It asks first; without a terminal it needs --yes.\n" +
			"With --json it prints the connection that is gone, and in keyRevoked whether\n" +
			"the key was revoked.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := s.findConnection(cmd.Context(), args[0], *owner)
			if err != nil {
				return err
			}
			if !yes {
				end, err := s.ConnectionKeyEnd(cmd.Context(), s.actor, c.ID)
				if err != nil {
					return err
				}
				warnKeyEnd(cmd, end)
			}
			err = confirmUnless(yes, cmd, "to remove the connection",
				fmt.Sprintf("Remove the connection of %s to %s?", c.OwnerName, c.Address()))
			if err != nil {
				return err
			}
			result, err := s.RemoveConnection(cmd.Context(), s.actor, c.ID)
			if err != nil {
				return err
			}
			warnUnrevoked(cmd, result)
			return present(cmd, api.NewRemovedConnection(result), [][]string{{"removed " + c.Address()}})
		}),
	}
	addYesFlag(cmd, &yes)
	return cmd
}

// changeAccountCommand returns a command that does something with a
// connection and needs nothing else.
func changeAccountCommand(owner *string, use, short string, change func(*service.Service, context.Context, service.Actor, uuid.UUID) (service.Connection, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := s.findConnection(cmd.Context(), args[0], *owner)
			if err != nil {
				return err
			}
			c, err = change(s.Service, cmd.Context(), s.actor, c.ID)
			if err != nil {
				return err
			}
			return presentConnection(cmd, c)
		}),
	}
}

func presentConnection(cmd *cobra.Command, c service.Connection) error {
	return present(cmd, api.NewConnection(c), connectionRows(c))
}

func connectionRows(c service.Connection) [][]string {
	rows := [][]string{
		{"Account:", c.Address()},
		{"Name:", c.DisplayName},
		{"Owner:", c.OwnerName},
		{"State:", connectionState(c)},
	}
	for _, permissions := range []struct {
		title string
		list  []misskey.Permission
	}{{"Lacks:", c.Permissions.Missing}, {"Unclear:", c.Permissions.Unknown}} {
		if len(permissions.list) == 0 {
			continue
		}
		var names []string
		for _, p := range permissions.list {
			names = append(names, string(p))
		}
		rows = append(rows, []string{permissions.title, strings.Join(names, " ")})
	}
	if len(c.Lacks()) > 0 {
		rows = append(rows, []string{"", `"mikao account set-key" asks the server for that; the connection stays as it is`})
	}
	return append(rows,
		[]string{"Connected:", formatTime(c.CreatedAt)},
		[]string{"Checked:", formatTime(c.CheckedAt)},
		[]string{"ID:", c.ID.String()},
	)
}

func connectionState(c service.Connection) string {
	if c.DisabledBy != "" {
		return "disabled by " + string(c.DisabledBy)
	}
	return string(c.State)
}
