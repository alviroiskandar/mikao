package main

import (
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

func scheduleCommand() *cobra.Command {
	cmd := group("schedule", "Write notes for later, and look what became of them")
	cmd.Long = `Write notes for later, and look what became of them. "mikao serve" posts them,
so it has to run at their time. One that is more than an hour late is not posted
but fails, and waits for a decision.

` + timeHelp
	account := addAccountFlags(cmd)
	addJSONFlag(cmd)
	cmd.AddCommand(
		scheduleListCommand(account), scheduleShowCommand(account),
		schedulePostCommand(account), scheduleReplyCommand(account), scheduleQuoteCommand(account),
		scheduleEditCommand(account), scheduleCancelCommand(account),
		scheduleRetryCommand(account), scheduleResolveCommand(account),
	)
	return cmd
}

// scheduledCommand completes a command about one scheduled post, whose id is
// the first argument. run returns the post to print and what was done.
func scheduledCommand(cmd *cobra.Command, account *accountFlags, run func(*cobra.Command, session, service.Connection, uuid.UUID, []string) (service.ScheduledPost, string, error)) *cobra.Command {
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		c, err := account.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		id, err := uuid.Parse(args[0])
		if err != nil {
			return usageError(`the scheduled post must be given by its id, as "mikao schedule list" prints it`)
		}
		p, done, err := run(cmd, s, c, id, args[1:])
		if err != nil {
			return aboutAccount(c, err)
		}
		return presentScheduled(cmd, c, done, p)
	})
	return cmd
}

func scheduleListCommand(account *accountFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "list --account <account>",
		Short: "List the scheduled posts, and those posted in the last seven days",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			c, err := account.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			found, err := s.ListScheduled(cmd.Context(), s.actor, c.ID)
			if err != nil {
				return err
			}
			list := api.NewScheduledPosts(c, found)
			rows := [][]string{{"TIME", "STATE", "ID", "TEXT"}}
			for _, p := range append(list.Waiting, list.Posted...) {
				about := c.Abilities().Words.Say("note ") + p.NoteID
				if p.Post != nil {
					about = excerpt(api.Note{Text: p.Post.Text, CW: optional(p.Post.CW)})
				} else if p.NoteID == "" {
					about = ""
				}
				rows = append(rows, []string{formatTime(p.At), stateLabel(p.State), p.ID, about})
			}
			return present(cmd, list, rows)
		}),
	}
}

// stateLabel names a state for people. The value itself, which JSON has and
// the database keeps, is spelled "cancelled".
func stateLabel[S ~string](state S) string {
	if string(state) == string(service.ScheduledCancelled) {
		return "canceled"
	}
	return string(state)
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func scheduleShowCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <id> --account <account>",
		Short: "Show a scheduled post",
		Args:  cobra.ExactArgs(1),
	}
	return scheduledCommand(cmd, account, func(cmd *cobra.Command, s session, c service.Connection, id uuid.UUID, _ []string) (service.ScheduledPost, string, error) {
		p, err := s.GetScheduled(cmd.Context(), s.actor, c.ID, id)
		return p, "Scheduled post of " + c.Address(), err
	})
}

const scheduleWriteHelp = `

The text is an argument, or "-" to read it from standard input. Files are
uploaded now.

A Mastodon server deletes a file after a day if no post has it, so a post with
files cannot be scheduled there for more than 23 hours from now.

` + timeHelp

// timeFlag is the option --at.
type timeFlag struct {
	text string
	at   time.Time
}

func addTimeFlag(cmd *cobra.Command) *timeFlag {
	var f timeFlag
	cmd.Flags().StringVar(&f.text, "at", "", "when to post it, such as 2026-12-31T18:00+09:00")
	return &f
}

// read finds out which time is meant, and says so if there is a doubt.
func (f *timeFlag) read(cmd *cobra.Command) error {
	if f.text == "" {
		return usageError("say when to post it with --at, such as 2026-12-31T18:00+09:00")
	}
	at, assumed, err := parseTime(f.text, time.Local)
	if err != nil {
		return err
	}
	if assumed {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "The time has no offset, so it is taken as %s, by the time zone of this system.\n", formatTime(at))
	}
	f.at = at
	return service.CheckScheduleTime(at)
}

func schedulePostCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "post [text] --at <time> --account <account>",
		Short: "Schedule a note",
		Long:  "Schedule a note of an account." + scheduleWriteHelp,
		Args:  cobra.MaximumNArgs(1),
	}
	flags := addPostFlags(cmd, newNotes)
	flags.later = addTimeFlag(cmd)
	addPostRun(cmd, account, flags)
	return cmd
}

func scheduleReplyCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reply <id> [text] --at <time> --account <account>",
		Short: "Schedule a reply to a note",
		Long:  "Schedule a reply to a note. It fails if the note is gone by then." + scheduleWriteHelp,
	}
	flags := addPostFlags(cmd, likeOther)
	flags.later = addTimeFlag(cmd)
	addNoteAboutRun(cmd, account, flags, false)
	return cmd
}

func scheduleQuoteCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quote <id> [text] --at <time> --account <account>",
		Short: "Schedule a quote of a note",
		Long:  "Schedule a quote of a note. It fails if the note is gone by then." + scheduleWriteHelp,
	}
	flags := addPostFlags(cmd, likeOther)
	flags.later = addTimeFlag(cmd)
	addNoteAboutRun(cmd, account, flags, true)
	return cmd
}

func scheduleEditCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edit <id> [text] --account <account>",
		Short: "Change the text, the time or anything else of a scheduled post",
		Long: `Change a scheduled post that waits or has failed. What is not named stays as it
is. --to, --file and --choice each replace all that the post has of them; an
empty --cw removes the content warning.

` + timeHelp,
		Args: cobra.RangeArgs(1, 2),
	}
	changes := addPostFlags(cmd, "default as it is")
	newTime := addTimeFlag(cmd)
	var noFiles, noPoll, alone bool
	cmd.Flags().BoolVar(&noFiles, "no-files", false, "remove the files from the post; on Misskey they stay in the drive of the account")
	cmd.Flags().BoolVar(&noPoll, "no-poll", false, "remove the poll")
	cmd.Flags().BoolVar(&alone, "no-reply", false, "make a reply or a quote a note of its own, as when the other note is gone")
	cmd.MarkFlagsMutuallyExclusive("no-files", "file")
	cmd.MarkFlagsMutuallyExclusive("no-poll", "choice")
	return scheduledCommand(cmd, account, func(cmd *cobra.Command, s session, c service.Connection, id uuid.UUID, args []string) (service.ScheduledPost, string, error) {
		fail := func(err error) (service.ScheduledPost, string, error) { return service.ScheduledPost{}, "", err }
		now, err := s.GetScheduled(cmd.Context(), s.actor, c.ID, id)
		if err != nil {
			return fail(err)
		}
		switch now.State {
		case service.ScheduledPosted:
			return fail(service.ErrScheduledPosted)
		case service.ScheduledCancelled:
			return fail(service.ErrScheduledCancelled)
		}
		is := cmd.Flags().Changed
		at := now.At
		if is("at") {
			if err := newTime.read(cmd); err != nil {
				return fail(err)
			}
			at = newTime.at
		}
		if err := changes.readOptions(); err != nil {
			return fail(err)
		}
		post, names := now.Content.Post, *now.Content
		if len(args) > 0 {
			if post.Text, err = textOf(cmd, args[0]); err != nil {
				return fail(err)
			}
		}
		if is("visibility") {
			post.Visibility = misskey.Visibility(changes.visibility)
		}
		if is("to") || post.Visibility != misskey.VisibilitySpecified && !c.Abilities().NamesRecipients {
			post.RecipientIDs, names.Recipients = nil, nil
		}
		if is("local-only") {
			post.LocalOnly = changes.post.LocalOnly
		}
		if is("cw") {
			post.CW = changes.post.CW
		}
		if is("file") || noFiles {
			post.FileIDs, names.Files = nil, nil
		}
		if is("choice") || noPoll {
			post.Poll = changes.post.Poll
		}
		if alone {
			post.ReplyID, post.QuoteID = "", ""
		}
		changes.post, changes.names = post, names
		if err := changes.complete(cmd, s, c); err != nil {
			return fail(err)
		}
		p, err := s.EditScheduled(cmd.Context(), s.actor, c.ID, id, now.Version, at, changes.content())
		if err != nil {
			return fail(fmt.Errorf("%w%s", err, uploaded(c, len(changes.files))))
		}
		return p, "Changed as " + c.Address(), nil
	})
}

func scheduleCancelCommand(account *accountFlags) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "cancel <id> --account <account>",
		Short: "Cancel a scheduled post and delete its text",
		Long: "Cancel a scheduled post and delete its text. It asks first; without a terminal it\n" +
			"needs --yes.",
		Args: cobra.ExactArgs(1),
	}
	addYesFlag(cmd, &yes)
	return scheduledCommand(cmd, account, func(cmd *cobra.Command, s session, c service.Connection, id uuid.UUID, _ []string) (service.ScheduledPost, string, error) {
		err := confirmUnless(yes, cmd, "to cancel the post", fmt.Sprintf("Cancel the scheduled post %s of %s and delete its text?", id, c.Address()))
		if err != nil {
			return service.ScheduledPost{}, "", err
		}
		p, err := s.CancelScheduled(cmd.Context(), s.actor, c.ID, id, 0)
		return p, "Canceled as " + c.Address(), err
	})
}

func scheduleRetryCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "retry <id> --account <account>",
		Short: "Send a failed scheduled post now",
		Args:  cobra.ExactArgs(1),
	}
	return scheduledCommand(cmd, account, func(cmd *cobra.Command, s session, c service.Connection, id uuid.UUID, _ []string) (service.ScheduledPost, string, error) {
		p, err := s.RetryScheduled(cmd.Context(), s.actor, c.ID, id, 0)
		return p, "To be sent now as " + c.Address(), err
	})
}

func scheduleResolveCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resolve <id> posted|not-posted --account <account>",
		Short: "Say whether a scheduled post was posted, if mikao does not know",
		Long: `Say whether a scheduled post was posted, if mikao does not know. Look for the note
first. "posted" deletes the text here. With "not-posted" it is sent at its time,
or now if that is over: if the note was there after all, it is there twice.

"posted" also confirms that you know about a problem of a post that was posted.`,
		Args: cobra.MatchAll(cobra.ExactArgs(2), func(_ *cobra.Command, args []string) error {
			if args[1] != "posted" && args[1] != "not-posted" {
				return usageError(`say "posted" or "not-posted"`)
			}
			return nil
		}),
	}
	return scheduledCommand(cmd, account, func(cmd *cobra.Command, s session, c service.Connection, id uuid.UUID, args []string) (service.ScheduledPost, string, error) {
		posted := args[0] == "posted"
		p, err := s.ResolveScheduled(cmd.Context(), s.actor, c.ID, id, 0, posted)
		if posted {
			return p, "Taken as posted by " + c.Address(), err
		}
		return p, "To be sent as " + c.Address(), err
	})
}

func presentScheduled(cmd *cobra.Command, c service.Connection, done string, scheduled service.ScheduledPost) error {
	p := api.NewScheduledPost(c, scheduled)
	text := noteText{words: c.Abilities().Words}
	text.line(done + ":")
	text.indented(func() { text.scheduled(p) })
	return presentText(cmd, p, text.String())
}

func (t *noteText) scheduled(p api.ScheduledPost) {
	t.line("ID: " + p.ID)
	t.line("Time: " + formatTime(p.At))
	t.line("State: " + stateLabel(p.State))
	if p.Problem != nil {
		t.line("Problem: " + p.Problem.Message)
	}
	for _, one := range p.Together {
		if one.ID != p.ID {
			t.line("Scheduled together with: " + one.Account + ", " + one.ID + " (" + stateLabel(one.State) + ")")
		}
	}
	if p.RetryAt != nil {
		t.line("Next try: " + formatTime(*p.RetryAt))
	}
	if p.State == service.ScheduledUnknown {
		t.line(`It may have been posted or not. Look for it, then use "mikao schedule resolve".`)
	}
	if p.NoteID != "" {
		t.line(t.words.Say("Note: ") + p.NoteID)
	}
	if p.Post == nil {
		return
	}
	about := t.words.Visibility(p.Post.Visibility)
	if p.Post.LocalOnly {
		about += ", local only"
	}
	t.line("Visibility: " + about)
	for _, u := range p.Recipients {
		t.line("To: " + acct(api.MisskeyUser{Username: u.Username, Host: u.Host}))
	}
	if p.Post.ReplyID != "" {
		t.line("Replies to: " + p.Post.ReplyID)
	}
	if p.Post.QuoteID != "" {
		t.line("Quotes: " + p.Post.QuoteID)
	}
	if p.Post.CW != "" {
		t.line("Content warning: " + p.Post.CW)
	}
	if p.Post.Language != "" {
		t.line("Language: " + p.Post.Language)
	}
	if p.Post.Sensitive {
		t.line("Its files are sensitive.")
	}
	for _, f := range p.Files {
		text := "File: " + f.Name
		if f.Sensitive {
			text += " (sensitive)"
		}
		if f.Description != "" {
			text += " " + f.Description
		}
		t.line(text)
	}
	if poll := p.Post.Poll; poll != nil {
		for i, choice := range poll.Choices {
			t.line(fmt.Sprintf("Choice %d: %s", i+1, choice))
		}
		if poll.OpenFor > 0 {
			t.line("The poll is open for: " + (time.Duration(poll.OpenFor) * time.Second).String())
		}
	}
	if p.Post.Text != "" {
		t.line("Text:")
		t.indented(func() {
			for line := range strings.SplitSeq(strings.ReplaceAll(p.Post.Text, "\r\n", "\n"), "\n") {
				t.line(line)
			}
		})
	}
}
