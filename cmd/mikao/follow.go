package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// addFollowFlag gives a command the option --follow. The command must have
// the options for pages, which it excludes.
func addFollowFlag(cmd *cobra.Command, follow *bool) {
	cmd.Flags().BoolVar(follow, "follow", false, "print new ones as they arrive, until Ctrl-C; not with --after or --limit")
	cmd.MarkFlagsMutuallyExclusive("follow", "after")
	cmd.MarkFlagsMutuallyExclusive("follow", "limit")
}

func followHelp(what string) string {
	return "With --follow, only new " + what + " are printed, the oldest first, as they arrive;\n" +
		"with --json too, each is an object on a line of its own. If the server cannot be\n" +
		"reached, mikao tries again and then prints what it has missed. Ctrl-C ends it with\n" +
		"the exit code 0. On Misskey servers, others can see the account as online\n" +
		"meanwhile."
}

func followTimeline(cmd *cobra.Command, s session, c service.Connection, name service.TimelineName, since string) error {
	if !c.Abilities().Live {
		return service.ErrNotSupported // Before it says that it waits.
	}
	if !slices.Contains(c.Abilities().Timelines, name) {
		return service.ErrNoTimeline
	}
	p := newFollowPrinter(cmd, c.Abilities().Words.Say("notes"))
	err := s.FollowTimeline(cmd.Context(), s.actor, c.ID, name, since, func(arrived service.Followed[misskey.Note]) error {
		return printFollowed(p, arrived, api.NewNote, func(t *noteText, n api.Note) { t.note(n, false) })
	})
	return p.end(err)
}

func followNotifications(cmd *cobra.Command, s session, c service.Connection) error {
	if !c.Abilities().Live {
		return service.ErrNotSupported
	}
	p := newFollowPrinter(cmd, "notifications")
	err := s.FollowNotifications(cmd.Context(), s.actor, c.ID, func(arrived service.Followed[service.NotificationGroup]) error {
		return printFollowed(p, arrived, api.NewNotification, func(t *noteText, n api.Notification) {
			t.notifications([]api.Notification{n})
		})
	})
	return p.end(err)
}

// followPrinter prints what arrives.
type followPrinter struct {
	ctx         context.Context
	out, errOut io.Writer
	asJSON      bool
	what        string
	printed     bool
}

func newFollowPrinter(cmd *cobra.Command, what string) *followPrinter {
	asJSON, _ := cmd.Flags().GetBool("json")
	p := &followPrinter{ctx: cmd.Context(), out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr(), asJSON: asJSON, what: what}
	if !asJSON {
		_, _ = fmt.Fprintf(p.errOut, "Waiting for new %s. Ctrl-C ends this.\n", what)
	}
	return p
}

func printFollowed[T, Shown any](p *followPrinter, arrived service.Followed[T], show func(T) Shown, write func(*noteText, Shown)) error {
	if arrived.Missed {
		// Also with --json: a program cannot tell from the others.
		_, _ = fmt.Fprintf(p.errOut, "Too many %s have arrived in the meantime. Some are left out here.\n", p.what)
	}
	for _, item := range arrived.Items {
		if p.asJSON {
			if err := writeJSONLine(p.out, show(item)); err != nil {
				return err
			}
			continue
		}
		var text noteText
		if p.printed {
			text.line("")
		}
		write(&text, show(item))
		if _, err := io.WriteString(p.out, text.String()); err != nil {
			return notPrinted(err)
		}
		p.printed = true
	}
	return nil
}

// end returns no error for the only way to end that is meant.
func (p *followPrinter) end(err error) error {
	if p.ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
