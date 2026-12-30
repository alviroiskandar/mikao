package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// accountFlags are the options that name the account to use.
type accountFlags struct{ account, owner string }

func addAccountFlags(cmd *cobra.Command) *accountFlags {
	var f accountFlags
	f.add(cmd)
	return &f
}

func (f *accountFlags) add(cmd *cobra.Command) {
	cmd.PersistentFlags().StringVar(&f.account, "account", "", "the account to use, as <user>@<host> or by the id of the connection")
	cmd.PersistentFlags().StringVar(&f.owner, "owner", "", "the user whose connection it is, by name or id, if several have connected the account")
}

func (f *accountFlags) find(ctx context.Context, s session) (service.Connection, error) {
	if f.account == "" {
		return service.Connection{}, usageError("name the account to use with --account <user>@<host>")
	}
	return s.findConnection(ctx, f.account, f.owner)
}

func timelineCommand() *cobra.Command {
	var (
		request service.NotesRequest
		follow  bool
	)
	cmd := &cobra.Command{
		Use:   "timeline <name> --account <account>",
		Short: "Show a timeline, the newest notes first",
		Long: "Show a timeline of an account, the newest notes first: home, local, social or\n" +
			"global. Of notes with a content warning, and of those that match a filter of the\n" +
			"account, it shows all but the content; \"mikao note show\" shows that, too. Notes\n" +
			"that a filter hides are left out. Mastodon servers have no social timeline.\n\n" + followHelp("notes"),
		Args:      cobra.ExactArgs(1),
		ValidArgs: service.TimelineName("").Values(),
	}
	flags := addAccountFlags(cmd)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		c, err := flags.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		if follow {
			return followTimeline(cmd, s, c, service.TimelineName(args[0]), request.Since)
		}
		found, err := s.ReadTimeline(cmd.Context(), s.actor, c.ID, service.TimelineName(args[0]), request)
		if err != nil {
			return notesInputError(err)
		}
		if err := presentNotePage(cmd, c, api.NewNotePage(found), request); err != nil {
			return err
		}
		if found.Older == "" && args[0] == string(service.TimelineHome) && c.Abilities().HomeEnds && !found.Preparing {
			hint(cmd, "The server keeps only the newest posts of a home timeline.")
		}
		return nil
	})
	addNotesFlags(cmd, &request)
	addJSONFlag(cmd)
	addFollowFlag(cmd, &follow)
	return cmd
}

// addNotesFlags gives a command the options that ask for a part of a list
// of notes.
func addNotesFlags(cmd *cobra.Command, request *service.NotesRequest) {
	cmd.Flags().StringVar(&request.Until, "after", "", "continue a list where the page before ended, with older notes")
	cmd.Flags().StringVar(&request.Since, "since", "", "show only notes that are newer than the one with this id")
	cmd.MarkFlagsMutuallyExclusive("after", "since")
	cmd.Flags().IntVar(&request.Limit, "limit", service.DefaultNotes,
		fmt.Sprintf("how many to print, up to %d", service.MaxNotes))
}

// notesInputError names the options as the command line does.
func notesInputError(err error) error {
	var input *service.InputError
	if errors.As(err, &input) && input.Field == "until" {
		input.Field = "after"
	}
	return err
}

// presentNotePage prints a part of a list of notes, and how to continue it.
func presentNotePage(cmd *cobra.Command, c service.Connection, page api.NotePage, request service.NotesRequest) error {
	text := noteText{words: c.Abilities().Words}
	text.notes(page.Items, false)
	if err := presentText(cmd, page, text.String()); err != nil {
		return err
	}
	if page.Preparing {
		hint(cmd, "The server is still putting this timeline together. Look again in a minute.")
	}
	if request.Since == "" {
		presentNext(cmd, "--after", page.Next)
	} else if len(page.Items) > 0 {
		presentNext(cmd, "--since", page.Newer)
	}
	return nil
}

func noteCommand() *cobra.Command {
	cmd := group("note", "Read, post and delete notes, react and vote")
	flags := addAccountFlags(cmd)
	addJSONFlag(cmd)
	cmd.AddCommand(
		noteShowCommand(flags), noteReactionsCommand(flags), notePostCommand(flags), noteReplyCommand(flags), noteQuoteCommand(flags),
		noteRenoteCommand(flags), noteDeleteCommand(flags), noteReactCommand(flags), noteUnreactCommand(flags),
		noteVoteCommand(flags),
	)
	return cmd
}

func noteShowCommand(flags *accountFlags) *cobra.Command {
	var after string
	cmd := &cobra.Command{
		Use:   "show <id> --account <account>",
		Short: "Show a note, what it replies to and the replies",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := flags.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			found, err := s.ReadThread(cmd.Context(), s.actor, c.ID, args[0], after)
			if err != nil {
				return err
			}
			thread := api.NewThread(found)
			text := noteText{words: c.Abilities().Words}
			text.notes(append(slices.Clone(thread.Ancestors), thread.Note), true)
			if len(thread.Replies.Items) > 0 {
				text.line("")
				text.line("Replies:")
				text.replies(thread.Replies)
			}
			if err := presentText(cmd, thread, text.String()); err != nil {
				return err
			}
			if thread.TooLong {
				hint(cmd, "The thread is too long for mikao to read it, so there is only this post.")
			}
			presentNext(cmd, "--after", thread.Replies.Next)
			return nil
		}),
	}
	cmd.Flags().StringVar(&after, "after", "", "continue the replies where the page before ended")
	return cmd
}

func noteReactionsCommand(flags *accountFlags) *cobra.Command {
	var reaction string
	var request service.PageRequest
	cmd := &cobra.Command{
		Use:   "reactions <id> --account <account>",
		Short: "Show who reacted to a note, the latest first",
		Long: "Show who reacted to a note, the latest first.\n\n" +
			"There can be fewer users than the note counts: a server names only those whom it\n" +
			"knows, and some leave out whom the account mutes or blocks.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := flags.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			page, err := s.ReadReactions(cmd.Context(), s.actor, c.ID, args[0], reaction, request)
			if err != nil {
				return err
			}
			shown := api.NewPage(page, api.NewUserReaction)
			rows := [][]string{{"USER", "NAME", "REACTION"}}
			for _, r := range shown.Items {
				rows = append(rows, []string{acct(r.User), r.User.Name, r.Reaction})
			}
			return presentPage(cmd, shown, rows, page.Next)
		}),
	}
	cmd.Flags().StringVar(&reaction, "reaction", "", "only those with this one, as the note names it, such as 👍 or :cat@.:")
	addUsersPageFlags(cmd, &request)
	return cmd
}

// presentText is present for what is no table. The text must have been
// escaped.
func presentText(cmd *cobra.Command, value any, text string) error {
	asJSON, err := cmd.Flags().GetBool("json")
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(cmd.OutOrStdout(), value)
	}
	_, err = io.WriteString(cmd.OutOrStdout(), text)
	return notPrinted(err)
}

// presentNext tells on standard error how to continue a list, unless it
// ends or --json says so already.
func presentNext(cmd *cobra.Command, option string, next *string) {
	if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON && next != nil {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "There may be more; continue with", option, escape(*next, ""))
	}
}

// hint tells something about a result on standard error, but not with --json,
// which has it as a field.
func hint(cmd *cobra.Command, text string) {
	if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), text)
	}
}

// noteText writes notes for people. Strangers write what is in them, so
// each line is escaped, and all but the first of a note are indented: no
// text can pass for another note.
type noteText struct {
	strings.Builder
	indent int
	// words are those that the users of the server know.
	words service.Words
}

// word returns what the server calls something that is called one or many.
func (t *noteText) word(note string) string {
	if t.words != service.WordsPosts {
		return note
	}
	return map[string]string{
		"note": "post", "renote": "boost", "renotes": "boosts", "Notes": "Posts", "Renote of": "Boost of",
		"home": "quiet public", "specified": "private mention",
		"posted a note": "posted", "renoted": "boosted", "reacted to": "favorited",
	}[note]
}

const noteIndent = 4

func (t *noteText) line(text string) {
	if text != "" {
		text = strings.Repeat(" ", t.indent) + escape(text, "")
	}
	_, _ = t.WriteString(text + "\n")
}

func (t *noteText) indented(write func()) {
	t.indent += noteIndent
	write()
	t.indent -= noteIndent
}

// notes writes a list. open shows what is behind content warnings.
func (t *noteText) notes(notes []api.Note, open bool) {
	for i, n := range notes {
		if i > 0 {
			t.line("")
		}
		t.note(n, open)
	}
}

func (t *noteText) replies(r api.Replies) {
	t.indented(func() {
		for i, reply := range r.Items {
			if i > 0 {
				t.line("")
			}
			t.note(reply.Note, true)
			if reply.Replies != nil && len(reply.Replies.Items) > 0 {
				t.line("")
				t.replies(*reply.Replies)
			}
		}
	})
}

func (t *noteText) note(n api.Note, open bool) {
	if n.Filtered != nil && n.Filtered.Hidden {
		t.line("Your filter " + strings.Join(n.Filtered.By, ", ") + " hides this " + t.word("note") + ".")
		t.indented(func() { t.line("ID: " + n.ID) })
		return
	}
	about := []string{formatTime(n.CreatedAt), cmp.Or(t.word(string(n.Visibility)), string(n.Visibility))}
	if n.EditedAt != nil {
		about = append(about, "edited "+formatTime(*n.EditedAt))
	}
	if n.LocalOnly {
		about = append(about, "local only")
	}
	if n.Channel != "" {
		about = append(about, "channel "+n.Channel)
	}
	name := acct(n.Author)
	if n.Author.Name != "" {
		name = n.Author.Name + " (" + name + ")"
	}
	t.line(name + ", " + strings.Join(about, ", "))
	t.indented(func() {
		t.line("ID: " + n.ID)
		if n.Reply != nil {
			t.reference("Replies to", *n.Reply)
		}
		if n.Filtered != nil {
			t.line("It matches your filter " + strings.Join(n.Filtered.By, ", ") + ".")
		}
		switch {
		case n.Filtered != nil && !open:
			t.line(`"mikao note show" shows the content.`)
		case n.Hidden:
			t.line("The author does not let this account see the note.")
		case n.CW != nil:
			t.line("Content warning: " + *n.CW)
			if !open {
				t.line(`"mikao note show" shows the content.`)
				break
			}
			t.content(n)
		default:
			t.content(n)
		}
		t.counts(n)
	})
}

func (t *noteText) content(n api.Note) {
	if n.Text != "" {
		for line := range strings.SplitSeq(strings.ReplaceAll(n.Text, "\r\n", "\n"), "\n") {
			t.line(line)
		}
	}
	for _, f := range n.Files {
		text := "File: " + f.URL + " (" + f.Type
		if f.Sensitive {
			text += ", sensitive"
		}
		text += ")"
		if f.Description != "" {
			text += " " + f.Description
		}
		t.line(text)
	}
	if n.Poll != nil {
		for i, c := range n.Poll.Choices {
			text := fmt.Sprintf("Choice %d: %s", i+1, c.Text)
			if !n.Poll.VotesHidden {
				text += " (" + count(c.Votes, "vote", "votes") + ")"
			}
			if c.Mine {
				text += ", chosen"
			}
			t.line(text)
		}
		if n.Poll.ExpiresAt != nil {
			t.line("The poll ends: " + formatTime(*n.Poll.ExpiresAt))
		}
	} else if n.HasPoll {
		t.line("It has a poll.")
	}
	if n.QuoteState != "" {
		t.line("It quotes a " + t.word("note") + ", which " + quoteStates[n.QuoteState] + ".")
	}
	if n.Renote != nil {
		what := t.word("Renote of")
		if !isPureRenote(n) {
			what = "Quotes"
		}
		if n.Renote.Note == nil {
			t.reference(what, *n.Renote)
			return
		}
		t.line(what + ":")
		t.indented(func() { t.note(*n.Renote.Note, false) })
	}
}

// isPureRenote reports whether a note that has another one adds nothing to it.
func isPureRenote(n api.Note) bool {
	return n.Text == "" && n.CW == nil && n.Reply == nil && len(n.Files) == 0 && !n.HasPoll
}

var quoteStates = map[misskey.QuoteState]string{
	misskey.QuotePending: "its author has not agreed to yet", misskey.QuoteRefused: "its author does not agree to",
	misskey.QuoteDeleted: "was deleted", misskey.QuoteMuted: "is by somebody whom the account mutes or blocks",
	misskey.QuoteUnavailable: "the account cannot see",
}

// reference writes a note that another one refers to on one line.
func (t *noteText) reference(what string, ref api.NoteRef) {
	text := what + ": " + ref.ID
	switch {
	case ref.Deleted:
		text += " (deleted)"
	case ref.Note != nil && ref.Note.Filtered != nil:
		text += " (your filter " + strings.Join(ref.Note.Filtered.By, ", ") + " covers it)"
	case ref.Note != nil:
		text += " by " + acct(ref.Note.Author)
		if start := excerpt(*ref.Note); start != "" {
			text += ": " + start
		}
	}
	t.line(text)
}

// excerpt returns the start of what a note shows at first.
func excerpt(n api.Note) string {
	const length = 60
	text := n.Text
	if n.CW != nil {
		text = *n.CW
	}
	text, _, more := strings.Cut(strings.TrimSpace(text), "\n")
	if utf8.RuneCountInString(text) > length {
		text, more = string([]rune(text)[:length]), true
	}
	if more {
		text += " ..."
	}
	return text
}

func (t *noteText) counts(n api.Note) {
	var parts []string
	if n.RepliesCount > 0 {
		parts = append(parts, count(n.RepliesCount, "reply", "replies"))
	}
	if n.RenotesCount > 0 {
		parts = append(parts, count(n.RenotesCount, t.word("renote"), t.word("renotes")))
	}
	for i, r := range n.Reactions {
		if i == 10 {
			parts = append(parts, fmt.Sprintf("and %d other reactions", len(n.Reactions)-i))
			break
		}
		text := fmt.Sprintf("%s %d", r.Reaction, r.Count)
		if r.Mine {
			text += " (one is yours)"
		}
		parts = append(parts, text)
	}
	if len(parts) > 0 {
		t.line(strings.Join(parts, ", "))
	}
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func acct(u api.MisskeyUser) string {
	if u.Host == "" {
		return "@" + u.Username
	}
	return "@" + u.Username + "@" + u.Host
}
