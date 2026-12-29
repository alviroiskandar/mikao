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
before you try again, for nothing keeps it from being posted twice.

On Mastodon, home is what is called quiet public there, and specified is a
private mention. A post there tells only those whom its text names, so mikao
writes the names of --to in front of it. A private mention goes to them and to
nobody else.`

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
	flags.StringArrayVar(&f.to, "to", nil, "with --visibility specified, a user who gets it, as @<user> or @<user>@<host>; can be repeated. On Mastodon, a user to name, with any visibility")
	flags.BoolVar(&f.post.LocalOnly, "local-only", false, "keep it on the account's server; refused if the server cannot do that")
	flags.StringVar(&f.post.CW, "cw", "", "a content warning, behind which the rest is hidden")
	flags.StringArrayVar(&f.files, "file", nil, "a file to attach; can be repeated")
	flags.StringArrayVar(&f.descriptions, "description", nil, "describes a file; the first is for the first --file, and so on")
	flags.BoolVar(&f.sensitive, "sensitive", false, "mark the files as sensitive (default on Mastodon as the account has set)")
	flags.StringArrayVar(&f.choices, "choice", nil, "a choice of a poll; repeat it for each")
	flags.BoolVar(&f.multiple, "multiple", false, "let everybody vote for several choices")
	flags.DurationVar(&f.openFor, "open-for", 0, "end the poll after this time, such as 24h (default no end; needed on Mastodon)")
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
			return fmt.Errorf("%w%s", aboutAccount(c, err), uploaded(c, len(f.files)))
		}
		return presentScheduled(cmd, c, "Scheduled as "+c.Address(), p)
	}
	posted, err := s.Post(cmd.Context(), s.actor, c.ID, service.NewSubmissionKey(), f.post)
	if err != nil {
		return fmt.Errorf("%w%s", aboutAccount(c, err), uploaded(c, len(f.files)))
	}
	return presentPosted(cmd, c, "Posted", posted)
}

// begin takes over what the account has set on its server for new posts, but
// for what the command line says. visibility is the one for this post.
func (f *postFlags) begin(visibility misskey.Visibility, set service.PostDefaults) {
	if f.post.Visibility == "" {
		f.post.Visibility = visibility
	}
	f.post.Language = set.Language
	f.post.Sensitive = set.Sensitive && len(f.files) > 0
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
	// Elsewhere, each file is marked when it is uploaded.
	if c.Abilities().SensitiveNotes && cmd.Flags().Changed("sensitive") {
		f.post.Sensitive = f.sensitive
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
			return aboutAccount(c, err)
		}
	}
	for i, path := range f.files {
		file, err := f.upload(cmd, s, c, i)
		if err != nil {
			return fmt.Errorf("%s: %s: %w%s", c.Address(), path, err, uploaded(c, i))
		}
		f.post.FileIDs = append(f.post.FileIDs, file.ID)
		f.names.Files = append(f.names.Files, service.ScheduledFileOf(file))
	}
	return nil
}

// uploaded reminds of files that nobody would look for.
func uploaded(c service.Connection, files int) string {
	if files == 0 {
		return ""
	}
	if !c.Abilities().KeepsFiles {
		return " (" + count(files, "file was", "files were") + " uploaded, and the server deletes what no post has after a day)"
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
	upload := service.NewFile{Name: filepath.Base(f.files[i]), Sensitive: f.sensitive && !c.Abilities().SensitiveNotes, Size: info.Size(), Content: file}
	if i < len(f.descriptions) {
		upload.Description = f.descriptions[i]
	}
	return s.UploadFile(cmd.Context(), s.actor, c.ID, upload)
}

func notePostCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "post [text] --account <account>",
		Short: "Post a note",
		Long: "Post a note with an account. On Mastodon, it takes its visibility and its language\n" +
			"from the settings of the account there. What is printed says who can see it." + noteWriteHelp,
		Args: cobra.MaximumNArgs(1),
	}
	addPostRun(cmd, account, addPostFlags(cmd, newNotes))
	return cmd
}

const newNotes = "default public, or on Mastodon as the account has set"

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
		set, err := s.ReadPostDefaults(cmd.Context(), s.actor, c.ID)
		if err != nil {
			return aboutAccount(c, err)
		}
		flags.begin(set.Visibility, set)
		return flags.submit(cmd, s, c)
	})
}

func noteReplyCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reply <id> [text] --account <account>",
		Short: "Reply to a note",
		Long: "Reply to a note. A reply to a direct note goes to everybody who takes part. On\n" +
			"Mastodon, every reply begins with the names of its author and of those whom it\n" +
			"names, as they would not be told of it otherwise." +
			noteWriteHelp,
	}
	addNoteAboutRun(cmd, account, addPostFlags(cmd, likeOther), false)
	return cmd
}

func noteQuoteCommand(account *accountFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quote <id> [text] --account <account>",
		Short: "Quote a note",
		Long: "Quote a note, that is, renote it with a text of one's own. On Mastodon, the author\n" +
			"of the other post is told of yours and can read it, also if it is for followers\n" +
			"and they are none." + noteWriteHelp,
	}
	addNoteAboutRun(cmd, account, addPostFlags(cmd, likeOther), true)
	return cmd
}

const likeOther = "default like the other note, and never wider. On Mastodon as the account has set, if that is narrower"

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
			return aboutAccount(c, err)
		}
		target := composer.Target
		flags.post.LocalOnly = flags.post.LocalOnly || target.LocalOnly
		flags.begin(composer.Visibility, composer.Defaults)
		if !slices.Contains(target.Visibilities, flags.post.Visibility) {
			return &service.InputError{Field: "visibility", Problem: "must be one of " + fmt.Sprint(target.Visibilities)}
		}
		// Who is named is told of a reply, whoever can see it.
		names := c.Abilities().NamesRecipients && !quote
		if names || flags.post.Visibility == misskey.VisibilitySpecified {
			for _, user := range target.Recipients {
				flags.addRecipient(user)
			}
			if target.Omitted > 0 {
				who := "who got the other note will not get this one"
				if names {
					who = "whom the other post names are not told of this one"
				}
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s %s; name them with --to.\n", count(target.Omitted, "user", "users"), who)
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
		Long: "Renote a note. \"mikao note delete\" with the id of the renote takes it back.\n" +
			"On Mastodon an account has one boost of each post: boosting again gives its id.\n\n" +
			"If the server gives no clear answer, the exit code is 5: look before you try\nagain.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := account.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			posted, err := s.Renote(cmd.Context(), s.actor, c.ID, service.NewSubmissionKey(), args[0], misskey.Visibility(visibility))
			if err != nil {
				return aboutAccount(c, err)
			}
			return presentPosted(cmd, c, "Renoted", posted)
		}),
	}
	cmd.Flags().StringVar(&visibility, "visibility", "", "who can see it: public, home or followers (default like the note, and never wider)")
	return cmd
}

func noteDeleteCommand(account *accountFlags) *cobra.Command {
	var yes, everywhere bool
	cmd := &cobra.Command{
		Use:   "delete <id> --account <account>",
		Short: "Delete a note of the account, or take back a renote",
		Long: "Delete a note that the account has written. With the id of a renote, this takes\n" +
			"it back. It asks first; without a terminal it needs --yes.\n\n" +
			"The id can also be that of a copy which the server of the account has of a note\n" +
			"by another account of the same user. The original is deleted then, as the account\n" +
			"that has written it, which the output names.\n\n" +
			"If several accounts posted the note together, only that of the one account is\n" +
			"deleted, and the others are named. With --everywhere theirs are deleted too. What\n" +
			"becomes of each is printed, and the exit code is 7 if some were not deleted. One\n" +
			"whose server cannot show it stays. mikao does not know what was posted together\n" +
			"before it had this command, unless it was scheduled.\n\n" +
			"Depending on the server, replies to the note and quotes of it are deleted with\n" +
			"it, also those by others.",
		Args: cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, err := account.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			if _, asks := terminal(cmd.InOrStdin()); !yes && !asks {
				return confirmUnless(yes, cmd, "to delete the note", "")
			}
			original, err := s.FindOriginal(cmd.Context(), s.actor, c.ID, args[0])
			if err != nil {
				return aboutAccount(c, err)
			}
			c = original.Connection
			if everywhere {
				return deleteEverywhere(cmd, s, original, yes)
			}
			others, err := s.OtherCopies(cmd.Context(), s.actor, c.ID, original.ID)
			if err != nil {
				return err
			}
			for _, other := range others {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s has posted it too, as %s; --everywhere deletes that as well.\n", other.Connection.Address(), other.ID)
			}
			about := original.ID
			if original.Note != nil {
				if text := excerpt(api.NewNote(*original.Note)); text != "" {
					about += fmt.Sprintf(" (%q)", text)
				}
			}
			err = confirmUnless(yes, cmd, "to delete the note",
				fmt.Sprintf(c.Abilities().Words.Say("Depending on the server, replies and quotes by others may be deleted with it. "+
					"Delete the note %s of %s for good?"), about, c.Address()))
			if err != nil {
				return err
			}
			if err := s.DeleteNote(cmd.Context(), s.actor, c.ID, original.ID); err != nil {
				return aboutAccount(c, err)
			}
			return present(cmd, api.DeletedNote{Account: c.Address(), ID: original.ID}, [][]string{{"Deleted as " + c.Address() + ": " + original.ID}})
		}),
	}
	addYesFlag(cmd, &yes)
	cmd.Flags().BoolVar(&everywhere, "everywhere", false, "also delete what other accounts have posted together with it")
	return cmd
}

// deleteEverywhere deletes a note and those that were posted together with it.
func deleteEverywhere(cmd *cobra.Command, s session, original service.NoteCopy, yes bool) error {
	copies, err := s.FindCopies(cmd.Context(), s.actor, original.Connection.ID, original.ID)
	if err != nil {
		return aboutAccount(original.Connection, err)
	}
	var notes []service.OwnNote
	var results []service.Deletion
	var lines []string
	for _, one := range copies {
		line := one.Connection.Address() + ": " + one.ID
		if one.Err != nil {
			results = append(results, service.Deletion{Connection: one.Connection, ID: one.ID, Outcome: service.NoteStays, Err: one.Err})
			lines = append(lines, line+" stays, as its server does not show it")
			continue
		}
		notes = append(notes, service.OwnNote{ConnectionID: one.Connection.ID, ID: one.ID})
		if one.Note != nil {
			if text := excerpt(api.NewNote(*one.Note)); text != "" {
				line += fmt.Sprintf(" (%q)", text)
			}
		}
		lines = append(lines, line)
	}
	if !yes {
		for _, line := range lines {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), escape(line, ""))
		}
	}
	if err := confirmUnless(yes, cmd, "to delete the notes",
		"Depending on the server, replies and quotes by others may be deleted too. Delete "+count(len(notes), "note", "notes")+" for good?"); err != nil {
		return err
	}
	deleted, err := s.DeleteNotes(cmd.Context(), s.actor, notes)
	if err != nil {
		return err
	}
	return presentDeletions(cmd, append(deleted, results...))
}

// presentDeletions prints what became of each note. The error has the exit code
// for all of them.
func presentDeletions(cmd *cobra.Command, results []service.Deletion) error {
	list := api.NewDeletions(results, explainInList)
	var text noteText
	var doubtful, stay []string
	again := "" // The note that was named may be gone, so it cannot name the rest.
	for _, r := range list.Results {
		line := r.Account + ": "
		switch r.Outcome {
		case service.NoteDeleted:
			line += "deleted " + r.ID
		case service.NoteGone:
			line += "was gone, " + r.ID
		case service.NoteUnknown:
			line += "unknown, " + r.ID
			doubtful = append(doubtful, r.Account)
		default:
			line += "not deleted, " + r.ID
			stay = append(stay, r.Account)
		}
		if r.Problem != nil {
			line += ": " + r.Problem.Message
		}
		text.line(line)
		if r.Outcome == service.NoteUnknown || r.Outcome == service.NoteStays {
			again += "\n  mikao note delete " + r.ID + " --account " + r.Account
		}
	}
	if len(stay) == len(results) {
		return &crossError{exitRefused, "nothing was deleted:\n" + strings.TrimSuffix(text.String(), "\n")}
	}
	err := presentText(cmd, list, text.String())
	var summary *crossError
	switch {
	case len(doubtful) > 0:
		summary = &crossError{exitUnknown, "it is not known whether it was deleted by " + strings.Join(doubtful, ", ")}
		if len(stay) > 0 {
			summary.message += ", and it was not by " + strings.Join(stay, ", ")
		}
	case len(stay) > 0:
		summary = &crossError{exitPartly, "not deleted by " + strings.Join(stay, ", ") + ", but by the others"}
	default:
		return err
	}
	summary.message += "; you can safely try again:" + again
	if err != nil {
		return fmt.Errorf("%w; %s", err, summary.message)
	}
	return summary
}

func noteReactCommand(account *accountFlags) *cobra.Command {
	cmd := changeNoteCommand(account, "react <id> [reaction] --account <account>", "React to a note", "Reacted", "Favourited", cobra.RangeArgs(1, 2),
		func(cmd *cobra.Command, s session, c service.Connection, args []string) (*misskey.Note, error) {
			if len(args) > 1 {
				return s.React(cmd.Context(), s.actor, c.ID, args[0], args[1])
			}
			if c.Abilities().Reactions {
				return nil, usageError("name the reaction: an emoji, or :name:")
			}
			return s.React(cmd.Context(), s.actor, c.ID, args[0], "\u2764")
		})
	cmd.Long = "React to a note with an emoji, or with :name: for a custom one of the account's\n" +
		"server. It takes the place of the reaction that the account may have there. The\n" +
		"server takes a heart instead if the note does not accept the reaction.\n\n" +
		"On Mastodon, this makes the post a favourite, and the reaction can be left out."
	return cmd
}

func noteUnreactCommand(account *accountFlags) *cobra.Command {
	return changeNoteCommand(account, "unreact <id> --account <account>", "Take back the reaction to a note", "Took back the reaction", "Took back the favourite", cobra.ExactArgs(1),
		func(cmd *cobra.Command, s session, c service.Connection, args []string) (*misskey.Note, error) {
			return s.Unreact(cmd.Context(), s.actor, c.ID, args[0])
		})
}

func noteVoteCommand(account *accountFlags) *cobra.Command {
	cmd := changeNoteCommand(account, "vote <id> <choice>... --account <account>", "Vote in the poll of a note", "Voted", "Voted", cobra.MinimumNArgs(2),
		func(cmd *cobra.Command, s session, c service.Connection, args []string) (*misskey.Note, error) {
			var choices []int
			for _, arg := range args[1:] {
				number, err := strconv.Atoi(arg)
				if err != nil || number < 1 {
					return nil, usageError(`the choice must be its number, as "mikao note show" prints it`)
				}
				choices = append(choices, number-1)
			}
			return s.Vote(cmd.Context(), s.actor, c.ID, args[0], choices...)
		})
	cmd.Long = "Vote in the poll of a note, by the number of the choice that \"mikao note show\"\n" +
		"prints. A vote cannot be taken back.\n\n" +
		"Where a poll allows several choices, each takes a command of its own. On Mastodon\n" +
		"one votes only once: name all that you choose."
	return cmd
}

// changeNoteCommand returns a command that does something with a note and
// prints it as it is then. done says what was done, and donePost in the words of
// Mastodon.
func changeNoteCommand(account *accountFlags, use, short, done, donePost string, args cobra.PositionalArgs, change func(*cobra.Command, session, service.Connection, []string) (*misskey.Note, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  args,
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
				return aboutAccount(c, err)
			}
			changed, what := api.NewChangedNote(c, now), done
			if c.Abilities().Words == service.WordsPosts {
				what = donePost
			}
			return presentText(cmd, changed, aboutNote(c, what, args[0], changed.Note))
		}),
	}
}

func presentPosted(cmd *cobra.Command, c service.Connection, done string, posted service.Posted) error {
	p := api.NewPosted(c, posted)
	if p.Warning != "" {
		// Not an error: whoever tries again would post it twice.
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), p.Warning)
	}
	return presentText(cmd, p, aboutNote(c, c.Abilities().Words.Say(done), p.ID, p.Note))
}

// aboutNote says what was done, and shows the note as far as it is known.
func aboutNote(c service.Connection, done, id string, n *api.Note) string {
	text := noteText{words: c.Abilities().Words}
	done += " as " + c.Address()
	if n == nil {
		text.line(done + ": " + id)
		return text.String()
	}
	text.line(done + ":")
	text.indented(func() { text.note(*n, true) })
	return text.String()
}
