package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

const noteWriteHelp = `

The text is an argument, or "-" to read it from standard input. If the server
gives no clear answer, the exit code is 5: the note may have been posted. Look
before you try again, for nothing keeps it from being posted twice.`

// postFlags are the options for what a note has besides its text.
type postFlags struct {
	post         service.Post
	visibility   string
	to           []string
	files        []string
	descriptions []string
	sensitive    bool
	choices      []string
	multiple     bool
	openFor      time.Duration

	// names describes what the post has only ids for.
	names service.ScheduledContent
	// later has the note scheduled in place of posting it, or is nil.
	later *timeFlag
}

func (f *postFlags) addRecipient(user misskey.User) {
	if slices.Contains(f.post.RecipientIDs, user.ID) {
		return
	}
	f.post.RecipientIDs = append(f.post.RecipientIDs, user.ID)
	f.names.Recipients = append(f.names.Recipients, service.ScheduledRecipient{ID: user.ID, Username: user.Username, Host: user.Host})
}

func addPostFlags(cmd *cobra.Command, visibility string) *postFlags {
	var f postFlags
	flags := cmd.Flags()
	flags.StringVar(&f.visibility, "visibility", "", "who can see it: public, home, followers or specified ("+visibility+")")
	flags.StringArrayVar(&f.to, "to", nil, "with --visibility specified, a user who gets it, as @<user> or @<user>@<host>; can be repeated")
	flags.BoolVar(&f.post.LocalOnly, "local-only", false, "keep it on the account's server; refused if the server cannot do that")
	flags.StringVar(&f.post.CW, "cw", "", "a content warning, behind which the rest is hidden")
	flags.StringArrayVar(&f.files, "file", nil, "a file to attach; can be repeated")
	flags.StringArrayVar(&f.descriptions, "description", nil, "describes a file; the first is for the first --file, and so on")
	flags.BoolVar(&f.sensitive, "sensitive", false, "mark the files as sensitive")
	flags.StringArrayVar(&f.choices, "choice", nil, "a choice of a poll; repeat it for each")
	flags.BoolVar(&f.multiple, "multiple", false, "let everybody vote for several choices")
	flags.DurationVar(&f.openFor, "open-for", 0, "end the poll after this time, such as 24h (default no end)")
	return &f
}

// read completes the post with the text, which args may have as its only
// element.
func (f *postFlags) read(cmd *cobra.Command, args []string) error {
	if f.later != nil {
		if err := f.later.read(cmd); err != nil {
			return err
		}
	}
	f.post.Visibility = misskey.Visibility(f.visibility)
	if len(args) > 0 {
		text, err := textOf(cmd, args[0])
		if err != nil {
			return err
		}
		f.post.Text = text
	}
	if strings.TrimSpace(f.post.Text) == "" && len(f.files)+len(f.choices) == 0 {
		return usageError(`there is no text; give it as an argument, or "-" to read it from standard input`)
	}
	return f.readOptions()
}

// readOptions looks for options that do not fit together, and reads the poll.
func (f *postFlags) readOptions() error {
	if len(f.descriptions) > len(f.files) {
		return usageError("there are more descriptions than files")
	}
	if f.sensitive && len(f.files) == 0 {
		return usageError("--sensitive is for files, and there are none")
	}
	if len(f.choices) > 0 {
		if f.openFor%time.Second != 0 {
			return usageError("--open-for must be whole seconds")
		}
		f.post.Poll = &service.PostPoll{Choices: f.choices, Multiple: f.multiple, OpenFor: int(f.openFor / time.Second)}
	} else if f.multiple || f.openFor != 0 {
		return usageError("--multiple and --open-for are for polls; add --choice")
	}
	return nil
}

// textOf returns the text that an argument gives or, as "-", standard input.
func textOf(cmd *cobra.Command, argument string) (string, error) {
	if argument != "-" {
		return argument, nil
	}
	return pipedText(cmd)
}

func pipedText(cmd *cobra.Command) (string, error) {
	read, err := await(cmd.Context(), func() ([]byte, error) {
		return io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxInputBytes+1))
	})
	switch {
	case err != nil:
		return "", fmt.Errorf("read the text: %w", err)
	case len(read) > maxInputBytes:
		return "", usageError("standard input is too long for a note")
	}
	return strings.TrimSuffix(string(read), "\n"), nil
}

// check finds mistakes before any file is uploaded.
func (f *postFlags) check(c service.Connection) error {
	post := f.post
	for i := range f.files {
		post.FileIDs = append(post.FileIDs, strconv.Itoa(i))
	}
	return c.CheckPost(post)
}

// submit finds the recipients, uploads the files and posts the note, or
// schedules it.
func (f *postFlags) submit(cmd *cobra.Command, s session, c service.Connection) error {
	if err := f.complete(cmd, s, c); err != nil {
		return err
	}
	if f.later != nil {
		p, err := s.Schedule(cmd.Context(), s.actor, c.ID, service.NewSubmissionKey(), f.later.at, f.content())
		if err != nil {
			return fmt.Errorf("%s: %w%s", c.Address(), err, uploaded(len(f.files)))
		}
		return presentScheduled(cmd, "Scheduled as "+c.Address(), api.NewScheduledPost(c, p))
	}
	posted, err := s.Post(cmd.Context(), s.actor, c.ID, service.NewSubmissionKey(), f.post)
	if err != nil {
		return fmt.Errorf("%s: %w%s", c.Address(), err, uploaded(len(f.files)))
	}
	return presentPosted(cmd, "Posted", api.NewPosted(c, posted))
}

func (f *postFlags) content() service.ScheduledContent {
	content := f.names
	content.Post = f.post
	return content
}

// complete adds the recipients and files to the post.
func (f *postFlags) complete(cmd *cobra.Command, s session, c service.Connection) error {
	ctx := cmd.Context()
	for _, name := range f.to {
		user, err := s.FindRecipient(ctx, s.actor, c.ID, name)
		if err != nil {
			return fmt.Errorf("%s: recipient %q: %w", c.Address(), name, err)
		}
		f.addRecipient(user)
	}
	if err := f.check(c); err != nil {
		return err
	}
	if len(f.files) > 0 && f.post.LocalOnly {
		// Otherwise the files would be uploaded for nothing. What is asked
		// here is not the last word: Post asks again.
		composer, err := s.ReadComposer(ctx, s.actor, c.ID, "", "")
		if err == nil && composer.LocalNotes == service.LocalNotesLeave {
			err = service.ErrLocalNotesLeave
		}
		if err != nil {
			return fmt.Errorf("%s: %w", c.Address(), err)
		}
	}
	for i, path := range f.files {
		file, err := f.upload(cmd, s, c, i)
		if err != nil {
			return fmt.Errorf("%s: %s: %w%s", c.Address(), path, err, uploaded(i))
		}
		f.post.FileIDs = append(f.post.FileIDs, file.ID)
		f.names.Files = append(f.names.Files, service.ScheduledFileOf(file))
	}
	return nil
}

// uploaded reminds of files that nobody would look for.
func uploaded(files int) string {
	if files == 0 {
		return ""
	}
	return " (" + count(files, "file was uploaded and stays", "files were uploaded and stay") + " in the drive of the account)"
}

func (f *postFlags) upload(cmd *cobra.Command, s session, c service.Connection, i int) (misskey.DriveFile, error) {
	file, err := os.Open(f.files[i])
	if err != nil {
		return misskey.DriveFile{}, usageError(err.Error())
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return misskey.DriveFile{}, err
	}
	if !info.Mode().IsRegular() {
		return misskey.DriveFile{}, usageError("is not a regular file")
	}
	upload := service.NewFile{Name: filepath.Base(f.files[i]), Sensitive: f.sensitive, Size: info.Size(), Content: file}
	if i < len(f.descriptions) {
		upload.Description = f.descriptions[i]
	}
	return s.UploadFile(cmd.Context(), s.actor, c.ID, upload)
}

func notePostCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "post [text] --account <account>",
		Short: "Post a note",
		Long:  "Post a note with an account." + noteWriteHelp,
		Args:  cobra.MaximumNArgs(1),
	}
	addPostRun(cmd, account, addPostFlags(cmd, "default public"))
	return cmd
}

// addPostRun completes a command that posts a note about nothing else.
func addPostRun(cmd *cobra.Command, account *accountFlags, flags *postFlags) {
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		c, err := account.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		if err := flags.read(cmd, args); err != nil {
			return err
		}
		if flags.post.Visibility == "" {
			flags.post.Visibility = misskey.VisibilityPublic
		}
		return flags.submit(cmd, s, c)
	})
}

func noteReplyCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reply <id> [text] --account <account>",
		Short: "Reply to a note",
		Long: "Reply to a note. A reply to a direct note goes to everybody who takes part." +
			noteWriteHelp,
	}
	addNoteAboutRun(cmd, account, addPostFlags(cmd, likeOther), false)
	return cmd
}

func noteQuoteCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quote <id> [text] --account <account>",
		Short: "Quote a note",
		Long:  "Quote a note, that is, renote it with a text of one's own." + noteWriteHelp,
	}
	addNoteAboutRun(cmd, account, addPostFlags(cmd, likeOther), true)
	return cmd
}

const likeOther = "default like the other note, and never wider"

// addNoteAboutRun completes a command that posts a note about another one.
func addNoteAboutRun(cmd *cobra.Command, account *accountFlags, flags *postFlags, quote bool) {
	cmd.Args = cobra.RangeArgs(1, 2)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		c, err := account.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		if err := flags.read(cmd, args[1:]); err != nil {
			return err
		}
		reply, about := args[0], ""
		if quote {
			reply, about = about, reply
		}
		flags.post.ReplyID, flags.post.QuoteID = reply, about
		composer, err := s.ReadComposer(cmd.Context(), s.actor, c.ID, reply, about)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Address(), err)
		}
		target := composer.Target
		flags.post.LocalOnly = flags.post.LocalOnly || target.LocalOnly
		if flags.post.Visibility == "" {
			flags.post.Visibility = target.Visibilities[0]
		}
		if !slices.Contains(target.Visibilities, flags.post.Visibility) {
			return &service.InputError{Field: "visibility", Problem: "must be one of " + fmt.Sprint(target.Visibilities)}
		}
		if flags.post.Visibility == misskey.VisibilitySpecified {
			for _, user := range target.Recipients {
				flags.addRecipient(user)
			}
			if target.Omitted > 0 {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s who got the other note will not get this one; name them with --to.\n",
					count(target.Omitted, "user", "users"))
			}
		}
		return flags.submit(cmd, s, c)
	})
}

func noteRenoteCommand(account *accountFlags) *cobra.Command {
	var visibility string
	cmd := &cobra.Command{
		Use:   "renote <id> --account <account>",
		Short: "Renote a note",
		Long: "Renote a note. \"mikao note delete\" with the id of the renote takes it back.\n\n" +
			"If the server gives no clear answer, the exit code is 5: look before you try\nagain.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := account.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			posted, err := s.Renote(cmd.Context(), s.actor, c.ID, service.NewSubmissionKey(), args[0], misskey.Visibility(visibility))
			if err != nil {
				return fmt.Errorf("%s: %w", c.Address(), err)
			}
			return presentPosted(cmd, "Renoted", api.NewPosted(c, posted))
		}),
	}
	cmd.Flags().StringVar(&visibility, "visibility", "", "who can see it: public, home or followers (default like the note, and never wider)")
	return cmd
}

func noteDeleteCommand(account *accountFlags) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <id> --account <account>",
		Short: "Delete a note of the account, or take back a renote",
		Long: "Delete a note that the account has written. With the id of a renote, this takes\n" +
			"it back. It asks first; without a terminal it needs --yes.\n\n" +
			"Depending on the server, replies to the note and quotes of it are deleted with\n" +
			"it, also those by others.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := account.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			err = confirmUnless(yes, cmd, "to delete the note",
				fmt.Sprintf("Depending on the server, replies and quotes by others may be deleted with it. "+
					"Delete the note %s of %s for good?", args[0], c.Address()))
			if err != nil {
				return err
			}
			if err := s.DeleteNote(cmd.Context(), s.actor, c.ID, args[0]); err != nil {
				return fmt.Errorf("%s: %w", c.Address(), err)
			}
			return present(cmd, api.DeletedNote{Account: c.Address(), ID: args[0]}, [][]string{{"Deleted as " + c.Address() + ": " + args[0]}})
		}),
	}
	addYesFlag(cmd, &yes)
	return cmd
}

func noteReactCommand(account *accountFlags) *cobra.Command {
	cmd := changeNoteCommand(account, "react <id> <reaction> --account <account>", "React to a note", "Reacted", 2,
		func(cmd *cobra.Command, s session, c service.Connection, args []string) (*misskey.Note, error) {
			return s.React(cmd.Context(), s.actor, c.ID, args[0], args[1])
		})
	cmd.Long = "React to a note with an emoji, or with :name: for a custom one of the account's\n" +
		"server. It takes the place of the reaction that the account may have there. The\n" +
		"server takes a heart instead if the note does not accept the reaction."
	return cmd
}

func noteUnreactCommand(account *accountFlags) *cobra.Command {
	return changeNoteCommand(account, "unreact <id> --account <account>", "Take back the reaction to a note", "Took back the reaction", 1,
		func(cmd *cobra.Command, s session, c service.Connection, args []string) (*misskey.Note, error) {
			return s.Unreact(cmd.Context(), s.actor, c.ID, args[0])
		})
}

func noteVoteCommand(account *accountFlags) *cobra.Command {
	cmd := changeNoteCommand(account, "vote <id> <choice> --account <account>", "Vote in the poll of a note", "Voted", 2,
		func(cmd *cobra.Command, s session, c service.Connection, args []string) (*misskey.Note, error) {
			number, err := strconv.Atoi(args[1])
			if err != nil || number < 1 {
				return nil, usageError(`the choice must be its number, as "mikao note show" prints it`)
			}
			return s.Vote(cmd.Context(), s.actor, c.ID, args[0], number-1)
		})
	cmd.Long = "Vote in the poll of a note, by the number of the choice that \"mikao note show\"\n" +
		"prints. A vote cannot be taken back."
	return cmd
}

// changeNoteCommand returns a command that does something with a note and
// prints it as it is then.
func changeNoteCommand(account *accountFlags, use, short, done string, args int, change func(*cobra.Command, session, service.Connection, []string) (*misskey.Note, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(args),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := account.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			now, err := change(cmd, s, c, args)
			var usage usageError
			if errors.As(err, &usage) {
				return err
			}
			if err != nil {
				return fmt.Errorf("%s: %w", c.Address(), err)
			}
			changed := api.NewChangedNote(c, now)
			return presentText(cmd, changed, aboutNote(done+" as "+c.Address(), args[0], changed.Note))
		}),
	}
}

func presentPosted(cmd *cobra.Command, done string, p api.Posted) error {
	if p.Warning != "" {
		// Not an error: whoever tries again would post it twice.
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), p.Warning)
	}
	return presentText(cmd, p, aboutNote(done+" as "+p.Account, p.ID, p.Note))
}

// aboutNote says what was done, and shows the note as far as it is known.
func aboutNote(done, id string, n *api.Note) string {
	var text noteText
	if n == nil {
		text.line(done + ": " + id)
		return text.String()
	}
	text.line(done + ":")
	text.indented(func() { text.note(*n, true) })
	return text.String()
}
