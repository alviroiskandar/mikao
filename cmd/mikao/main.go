// Command mikao is a web client for Misskey and Mastodon and its administration tool.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"mikao/internal/version"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// run runs a command line and returns the exit code.
func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	root := rootCommand()
	root.SetArgs(args)
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errOut)

	// Whatever fails before a command runs is a mistake in its usage.
	// Cobra has no type for these errors.
	started := false
	beforeRun(root, func() { started = true })
	err := root.ExecuteContext(ctx)
	if err == nil {
		return exitOK
	}
	if !started {
		err = usageError(err.Error())
	}
	message, code := explain(ctx, err)
	_, _ = fmt.Fprintln(errOut, "mikao:", escape(message, "\n\t"))
	return code
}

// beforeRun has call run before what cmd and the commands below it do.
func beforeRun(cmd *cobra.Command, call func()) {
	if inner := cmd.RunE; inner != nil {
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			call()
			return inner(cmd, args)
		}
	}
	for _, child := range cmd.Commands() {
		beforeRun(child, call)
	}
}

func rootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "mikao",
		Short:         "A web client for several Misskey and Mastodon accounts",
		Long:          "A web client for several Misskey and Mastodon accounts, and its administration.\n\n" + exitCodesHelp,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.AddCommand(
		bootstrapCommand(), migrateCommand(), serveCommand(), healthcheckCommand(), versionCommand(),
		userCommand(), accountCommand(), keyCommand(), auditCommand(), settingsCommand(),
		timelineCommand(), hashtagsCommand(), hashtagCommand(), noteCommand(), scheduleCommand(), crosspostCommand(),
		profileCommand(), followCommand(), unfollowCommand(), followRequestsCommand(), notificationsCommand(),
	)
	return root
}

// group returns a command that only holds others. Cobra by itself would
// answer an unknown one with the help and success.
func group(use, short string, commands ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := cmd.CommandPath()
			return usageError(fmt.Sprintf("%s needs a command; %q lists them", path, path+" --help"))
		},
	}
	cmd.AddCommand(commands...)
	return cmd
}

func versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "mikao", version.Version)
			return err
		},
	}
}
