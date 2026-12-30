package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

func crosspostCommand() *cobra.Command {
	cmd := group("crosspost", "Post the same note with several accounts, now or later",
		crosspostPostCommand(), crosspostEditCommand(), crosspostCancelCommand(), crosspostSetsCommand())
	addJSONFlag(cmd)
	return cmd
}

const crosspostHelp = `

Nothing is sent before each account has been checked. After that, one server can
still refuse what others have posted already. The output names every account with
what became of it, and the exit code sums it up:
  0  all accounts have posted
  5  of one, it is not known: look before you try that one again
  7  some have posted, and the others surely have not: run the command again
     for those only
With 2, 3 and 4, none has posted. Standard error says why, for each account.

`

// targetFlags name several accounts of one user.
type targetFlags struct {
	accounts   []string
	set, owner string
}

func (f *targetFlags) add(cmd *cobra.Command, withSet bool) {
	cmd.Flags().StringArrayVar(&f.accounts, "account", nil, "an account to use, as <user>@<host> or by the id of the connection; repeat it for each")
	cmd.Flags().StringVar(&f.owner, "owner", "", "the user whose connections they are, by name or id, if several have connected the accounts")
	if withSet {
		cmd.Flags().StringVar(&f.set, "set", "", `the accounts of a choice that "mikao crosspost sets save" has saved`)
	}
}

func (f *targetFlags) find(ctx context.Context, s session) ([]service.Connection, error) {
	var found []service.Connection
	if f.set != "" {
		set, err := s.findAccountSet(ctx, f.set, f.owner)
		if err != nil {
			return nil, err
		}
		// Nobody looks at the accounts here before they post.
		if set.Missing > 0 {
			return nil, fmt.Errorf("%q: %w", set.Name, errSetShrunk)
		}
		found = set.Accounts
	}
	for _, name := range f.accounts {
		c, err := s.findConnection(ctx, name, f.owner)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(found, func(other service.Connection) bool { return other.ID == c.ID }) {
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return nil, usageError("name the accounts to use with --account <user>@<host>, once for each")
	}
	return found, nil
}

var errSetShrunk = errors.New(`accounts were removed since this choice was saved; look at it with "mikao crosspost sets list" and save it again`)

func (s session) findAccountSet(ctx context.Context, name, owner string) (service.AccountSet, error) {
	var ownerID *uuid.UUID
	if owner != "" {
		user, err := s.findUser(ctx, owner)
		if err != nil {
			return service.AccountSet{}, err
		}
		ownerID = &user.ID
	}
	set, err := s.FindAccountSet(ctx, s.actor, name, ownerID)
	if err != nil {
		return service.AccountSet{}, fmt.Errorf("the choice of accounts %q: %w", name, err)
	}
	return set, nil
}

// ownTexts reads the option --text for the accounts it names.
func ownTexts(options []string, accounts []string) (map[string]*string, error) {
	texts := map[string]*string{}
	for _, option := range options {
		account, text, found := strings.Cut(option, "=")
		if !found {
			return nil, usageError("--text must be like <user>@<host>=<text>")
		}
		i := slices.IndexFunc(accounts, func(name string) bool { return strings.EqualFold(name, account) })
		if i < 0 {
			return nil, usageError(fmt.Sprintf("--text is for %q, which is none of the accounts", account))
		}
		texts[accounts[i]] = &text
	}
	return texts, nil
}

const ownTextHelp = "a text for one account in place of the common one, as <user>@<host>=<text>; can be repeated"

// addCrosspostFlags adds the options of a note that several accounts can post.
func addCrosspostFlags(cmd *cobra.Command, visibility string, hidden ...string) *postFlags {
	flags := addPostFlags(cmd, visibility)
	cmd.Flags().Lookup("visibility").Usage = "who can see it: public, home or followers (" + visibility + ")"
	for _, name := range append(hidden, "to", "local-only") {
		cmd.Flags().Lookup(name).Hidden = true
	}
	return flags
}

func checkCrosspostFlags(cmd *cobra.Command) error {
	for _, name := range []string{"to", "local-only", "file", "description", "sensitive"} {
		if f := cmd.Flags().Lookup(name); f.Hidden && f.Changed {
			return usageError("--" + name + " is not possible with several accounts")
		}
	}
	return nil
}

func crosspostPostCommand() *cobra.Command {
	var targets targetFlags
	var own []string
	cmd := &cobra.Command{
		Use:   "post [text] --account <account> --account <account>",
		Short: "Post a note with several accounts, or schedule it with --at",
		Long: `Post a note with several accounts of one user, at once or with --at at a time.

The text is an argument, or "-" to read it from standard input. Names of users
need their server, as in @bob@misskey.example, if the accounts are on several
servers. Files are uploaded once for each account. With --at, all posts are
scheduled or none is.` + crosspostHelp + timeHelp,
		Args: cobra.MaximumNArgs(1),
	}
	targets.add(cmd, true)
	flags := addCrosspostFlags(cmd, "default public")
	at := addTimeFlag(cmd)
	cmd.Flags().StringArrayVar(&own, "text", nil, ownTextHelp)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		ctx := cmd.Context()
		if err := checkCrosspostFlags(cmd); err != nil {
			return err
		}
		connections, err := targets.find(ctx, s)
		if err != nil {
			return err
		}
		if at.text != "" {
			flags.later = at
		}
		var names []string
		for _, c := range connections {
			names = append(names, c.Address())
		}
		texts, err := ownTexts(own, names)
		if err != nil {
			return err
		}
		if len(args) == 0 && len(texts) == len(names) {
			args = []string{*texts[names[0]]} // Nobody posts it.
		}
		if err := flags.read(cmd, args); err != nil {
			return err
		}
		if flags.post.Visibility == "" {
			flags.post.Visibility = misskey.VisibilityPublic
		}
		p := service.CrossPost{Post: flags.post}
		for _, c := range connections {
			t := service.CrossTarget{ConnectionID: c.ID, Key: service.NewSubmissionKey(), Text: texts[c.Address()]}
			for i := range flags.files {
				t.Files = append(t.Files, service.ScheduledFile{ID: strconv.Itoa(i), Sensitive: flags.sensitive}) // for the check
			}
			p.Targets = append(p.Targets, t)
		}
		var when *time.Time
		if flags.later != nil {
			when = &at.at
		}
		results, err := s.CheckCrossPost(ctx, s.actor, p, when)
		if err != nil {
			return err
		}
		if !service.AllCross(results, service.CrossNotSent) {
			return presentCross(cmd, results, "posted")
		}
		for _, r := range results {
			for _, warning := range r.Warnings {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), r.Connection.Address()+":", escape(warning.Text, ""))
			}
		}
		if err := markFiles(cmd, s, flags, connections, p.Targets); err != nil {
			return err
		}
		if err := uploadToAll(cmd, s, flags, connections, p.Targets); err != nil {
			return err
		}
		done := "posted"
		if flags.later != nil {
			done = "scheduled"
			results, err = s.CrossSchedule(ctx, s.actor, flags.later.at, p)
		} else {
			// Whoever interrupts it still learns what became of it.
			results, err = s.CrossPost(context.WithoutCancel(ctx), s.actor, p)
		}
		if err != nil {
			return err
		}
		return presentCross(cmd, results, done)
	})
	return cmd
}

// uploadToAll uploads the files for each account. If one fails, nothing is posted.
func uploadToAll(cmd *cobra.Command, s session, flags *postFlags, connections []service.Connection, targets []service.CrossTarget) error {
	uploads := 0
	for i, c := range connections {
		for n, path := range flags.files {
			file, err := flags.upload(cmd, s, c, n)
			if err != nil {
				stay := ""
				if uploads > 0 {
					stay = " (nothing was posted; " + count(uploads, "file was uploaded and stays", "files were uploaded and stay") + " in the drives of the accounts)"
				}
				return fmt.Errorf("%s: %s: %w%s", c.Address(), path, err, stay)
			}
			uploads++
			// A server that marks the note says nothing of a file.
			sensitive := targets[i].Files[n].Sensitive
			targets[i].Files[n] = service.ScheduledFileOf(file)
			targets[i].Files[n].Sensitive = sensitive
		}
	}
	return nil
}

// markFiles says which files are sensitive where the server marks the note and
// not each file: as the command line says, or else as the account has set.
func markFiles(cmd *cobra.Command, s session, flags *postFlags, connections []service.Connection, targets []service.CrossTarget) error {
	for i, c := range connections {
		if len(flags.files) == 0 || !c.Abilities().SensitiveNotes {
			continue
		}
		sensitive := flags.sensitive
		if !cmd.Flags().Changed("sensitive") {
			rules, err := s.ReadPostRules(cmd.Context(), s.actor, c.ID)
			if err != nil {
				return aboutAccount(c, err)
			}
			sensitive = rules.Defaults.Sensitive
		}
		for n := range targets[i].Files {
			targets[i].Files[n].Sensitive = sensitive
		}
	}
	return nil
}

// crossError sums up what became of several accounts, if it is not all well.
type crossError struct {
	code    int
	message string
}

func (e *crossError) Error() string { return e.message }

// explainInList describes the error of one account where its address stands
// before that.
func explainInList(c service.Connection, err error) api.CrossPostProblem {
	message, _ := explain(context.Background(), aboutAccount(c, err))
	return api.CrossPostProblem{Message: strings.TrimPrefix(message, c.Address()+": ")}
}

// presentCross prints what became of each account. verb says what was to be
// done, such as "posted". The error has the exit code for all of them.
func presentCross(cmd *cobra.Command, results []service.CrossResult, verb string) error {
	list := api.NewCrossPostResults(results, explainInList)
	var text noteText
	for _, r := range list.Results {
		line := r.Account + ": "
		switch r.Outcome {
		case service.CrossPosted:
			line += "posted, note " + r.NoteID
		case service.CrossScheduled:
			line += verb + ", " + r.Scheduled.ID + " at " + formatTime(r.Scheduled.At)
		case service.CrossSending:
			line += "still being sent"
		case service.CrossUnknown:
			line += "unknown"
		default:
			line += "not " + verb
		}
		if r.Problem != nil {
			line += ": " + r.Problem.Message
		}
		text.line(line)
		if r.Warning != "" {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), r.Account+":", r.Warning)
		}
	}
	summary := crossSummary(results, verb)
	if summary != nil && summary.code != exitUnknown && summary.code != exitPartly {
		// Nothing was done. That is an error like any other.
		summary.message += ":\n" + strings.TrimSuffix(text.String(), "\n")
		return summary
	}
	err := presentText(cmd, list, text.String())
	switch {
	case summary == nil:
		return err
	case err != nil: // What was done must not be done again.
		return fmt.Errorf("%w; %s", err, summary.message)
	}
	return summary
}

// crossSummary returns nil if all was done.
func crossSummary(results []service.CrossResult, verb string) *crossError {
	var doubtful, not []string
	done, input := 0, false
	for _, r := range results {
		var wrong *service.InputError
		switch r.Outcome {
		case service.CrossPosted, service.CrossScheduled:
			done++
		case service.CrossSending, service.CrossUnknown:
			doubtful = append(doubtful, r.Connection.Address())
		default:
			not = append(not, r.Connection.Address())
			input = input || errors.As(r.Err, &wrong)
		}
	}
	says := ""
	if len(not) > 0 {
		says = "not " + verb + " with " + strings.Join(not, ", ")
	}
	switch {
	case len(doubtful) > 0:
		if says != "" {
			says = "; " + says
		}
		return &crossError{exitUnknown, "it is not known whether it was " + verb + " with " + strings.Join(doubtful, ", ") + ", so look before you try again" + says}
	case len(not) == 0:
		return nil
	case done > 0:
		return &crossError{exitPartly, says + ", but with the others"}
	case input:
		return &crossError{exitUsage, "nothing was " + verb}
	}
	return &crossError{exitRefused, "nothing was " + verb}
}

// together returns the scheduled post that a command names, and those that
// were scheduled with it, itself included.
func together(cmd *cobra.Command, s session, account *accountFlags, idText string) (service.ScheduledPost, []service.ScheduledTogether, error) {
	c, err := account.find(cmd.Context(), s)
	if err != nil {
		return service.ScheduledPost{}, nil, err
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return service.ScheduledPost{}, nil, usageError(`the scheduled post must be given by its id, as "mikao schedule list" prints it`)
	}
	p, err := s.GetScheduled(cmd.Context(), s.actor, c.ID, id)
	if err != nil {
		return service.ScheduledPost{}, nil, fmt.Errorf("%s: %w", c.Address(), err)
	}
	if len(p.Together) < 2 {
		return service.ScheduledPost{}, nil, usageError(`this post was scheduled alone; use "mikao schedule"`)
	}
	return p, p.Together, nil
}

func stillWaits(p service.ScheduledTogether) bool {
	return p.State == service.ScheduledPending || p.State == service.ScheduledFailed
}

func crosspostEditCommand() *cobra.Command {
	var account accountFlags
	var own []string
	var rest, noPoll bool
	cmd := &cobra.Command{
		Use:   "edit <id> [text] --account <account>",
		Short: "Change posts that were scheduled together",
		Long: `Change posts that were scheduled together, all of them or none. Name one of them
with its account. What is not named stays as it is, and so do the files and the
texts that accounts have of their own.

If one of them was posted already, or is being sent, nothing is changed. With
--rest, those are left out and the others are changed.

` + timeHelp,
		Args: cobra.RangeArgs(1, 2),
	}
	account.add(cmd)
	flags := addCrosspostFlags(cmd, "default as it is", "file", "description", "sensitive")
	newTime := addTimeFlag(cmd)
	cmd.Flags().StringArrayVar(&own, "text", nil, ownTextHelp)
	cmd.Flags().BoolVar(&rest, "rest", false, "leave out those that cannot be changed any more")
	cmd.Flags().BoolVar(&noPoll, "no-poll", false, "remove the poll")
	cmd.MarkFlagsMutuallyExclusive("no-poll", "choice")
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		if err := checkCrosspostFlags(cmd); err != nil {
			return err
		}
		if err := flags.readOptions(); err != nil {
			return err
		}
		p, all, err := together(cmd, s, &account, args[0])
		if err != nil {
			return err
		}
		var late, names []string
		var posts []service.ScheduledTogether
		for _, one := range all {
			if stillWaits(one) {
				posts, names = append(posts, one), append(names, one.Address)
			} else {
				late = append(late, fmt.Sprintf("%s (%s)", one.Address, stateLabel(one.State)))
			}
		}
		if len(posts) == 0 {
			return &crossError{exitRefused, "none of them can be changed any more: " + strings.Join(late, ", ")}
		}
		if len(late) > 0 && !rest {
			return &crossError{exitRefused, "nothing was changed, as these cannot be any more: " + strings.Join(late, ", ") + "; add --rest to change the others"}
		}
		texts, err := ownTexts(own, names)
		if err != nil {
			return err
		}
		if p.Content == nil { // Another one has what they share.
			if p, err = s.GetScheduled(cmd.Context(), s.actor, posts[0].ConnectionID, posts[0].ID); err != nil {
				return err
			}
			if p.Content == nil {
				return service.ErrScheduledChanged
			}
		}
		post, at := p.Content.Post, p.At
		post.FileIDs = nil
		is := cmd.Flags().Changed
		if is("at") {
			if err := newTime.read(cmd); err != nil {
				return err
			}
			at = newTime.at
		}
		if is("visibility") {
			post.Visibility = misskey.Visibility(flags.visibility)
		}
		if is("cw") {
			post.CW = flags.post.CW
		}
		if is("choice") || noPoll {
			post.Poll = flags.post.Poll
		}
		common := slices.IndexFunc(posts, func(one service.ScheduledTogether) bool { return !one.OwnText })
		if common >= 0 {
			post.Text = posts[common].Text
		}
		if len(args) > 1 {
			if common < 0 {
				return usageError("each of the accounts has a text of its own; change them with --text")
			}
			if post.Text, err = textOf(cmd, args[1]); err != nil {
				return err
			}
		}
		var changed []service.CrossScheduledPost
		for _, one := range posts {
			text := texts[one.Address]
			if text == nil && one.OwnText {
				text = &one.Text
			}
			changed = append(changed, service.CrossScheduledPost{ConnectionID: one.ConnectionID, ID: one.ID, Version: one.Version, Text: text})
		}
		results, err := s.EditCrossScheduled(cmd.Context(), s.actor, at, post, changed)
		if err != nil {
			return err
		}
		return presentCross(cmd, results, "changed")
	})
	return cmd
}

func crosspostCancelCommand() *cobra.Command {
	var account accountFlags
	var yes bool
	cmd := &cobra.Command{
		Use:   "cancel <id> --account <account>",
		Short: "Cancel posts that were scheduled together",
		Long: `Cancel posts that were scheduled together, and delete their texts. Name one of
them with its account. Those that still wait or have failed are canceled, also
if it is too late for others; the output says which. The exit code is 7 then. It
asks first; without a terminal it needs --yes.`,
		Args: cobra.ExactArgs(1),
	}
	account.add(cmd)
	addYesFlag(cmd, &yes)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		_, all, err := together(cmd, s, &account, args[0])
		if err != nil {
			return err
		}
		var names []string
		var posts []service.CrossScheduledPost
		for _, one := range all {
			posts = append(posts, service.CrossScheduledPost{ConnectionID: one.ConnectionID, ID: one.ID})
			if stillWaits(one) {
				names = append(names, one.Address)
			}
		}
		if len(names) == 0 {
			return &crossError{exitRefused, "none of them waits any more"}
		}
		if err := confirmUnless(yes, cmd, "to cancel the posts",
			"Cancel the scheduled posts of "+strings.Join(names, ", ")+" and delete their texts?"); err != nil {
			return err
		}
		results, err := s.CancelCrossScheduled(cmd.Context(), s.actor, posts)
		if err != nil {
			return err
		}
		return presentCross(cmd, results, "canceled")
	})
	return cmd
}

func crosspostSetsCommand() *cobra.Command {
	return group("sets", "Save choices of accounts to post with",
		setsListCommand(), setsSaveCommand(), setsChangeCommand(), setsDeleteCommand())
}

func presentSet(cmd *cobra.Command, set service.AccountSet) error {
	return present(cmd, api.NewAccountSet(set), setRows([]service.AccountSet{set}))
}

func setRows(sets []service.AccountSet) [][]string {
	rows := [][]string{{"NAME", "ACCOUNTS"}}
	for _, set := range sets {
		var names []string
		for _, c := range set.Accounts {
			name := c.Address()
			if c.State != service.StateActive {
				name += " (" + string(c.State) + ")"
			}
			names = append(names, name)
		}
		if set.Missing > 0 {
			names = append(names, fmt.Sprintf("and %d removed since", set.Missing))
		}
		rows = append(rows, []string{set.Name, strings.Join(names, ", ")})
	}
	return rows
}

func setsListCommand() *cobra.Command {
	var owner string
	cmd := &cobra.Command{
		Use:   "list --owner <user>",
		Short: "List the saved choices of a user",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			if owner == "" {
				return usageError("name the user with --owner")
			}
			user, err := s.findUser(cmd.Context(), owner)
			if err != nil {
				return err
			}
			sets, err := s.ListAccountSets(cmd.Context(), s.actor, user.ID)
			if err != nil {
				return err
			}
			return present(cmd, api.NewAccountSets(sets), setRows(sets))
		}),
	}
	cmd.Flags().StringVar(&owner, "owner", "", "the user, by name or id")
	return cmd
}

func idsOf(connections []service.Connection) []uuid.UUID {
	var ids []uuid.UUID
	for _, c := range connections {
		ids = append(ids, c.ID)
	}
	return ids
}

func setsSaveCommand() *cobra.Command {
	var targets targetFlags
	cmd := &cobra.Command{
		Use:   "save <name> --account <account>",
		Short: "Save a choice of accounts under a name",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			connections, err := targets.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			set, err := s.CreateAccountSet(cmd.Context(), s.actor, args[0], idsOf(connections))
			if err != nil {
				return err
			}
			return presentSet(cmd, set)
		}),
	}
	targets.add(cmd, false)
	return cmd
}

func setsChangeCommand() *cobra.Command {
	var targets targetFlags
	var name string
	cmd := &cobra.Command{
		Use:   "change <name>",
		Short: "Give a saved choice another name or other accounts",
		Long:  "Give a saved choice another name with --name, or other accounts with --account,\nwhich replace all that it has.",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			set, err := s.findAccountSet(cmd.Context(), args[0], targets.owner)
			if err != nil {
				return err
			}
			if name == "" && len(targets.accounts) == 0 {
				return usageError("say what to change with --name or --account")
			}
			accounts := set.Accounts
			if len(targets.accounts) > 0 {
				if accounts, err = targets.find(cmd.Context(), s); err != nil {
					return err
				}
			}
			if name == "" {
				name = set.Name
			}
			set, err = s.ChangeAccountSet(cmd.Context(), s.actor, set.ID, name, idsOf(accounts))
			if err != nil {
				return err
			}
			return presentSet(cmd, set)
		}),
	}
	targets.add(cmd, false)
	cmd.Flags().StringVar(&name, "name", "", "the new name")
	return cmd
}

func setsDeleteCommand() *cobra.Command {
	var owner string
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete a saved choice; the accounts stay",
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			set, err := s.findAccountSet(cmd.Context(), args[0], owner)
			if err != nil {
				return err
			}
			if err := s.DeleteAccountSet(cmd.Context(), s.actor, set.ID); err != nil {
				return err
			}
			return present(cmd, api.NewAccountSet(set), [][]string{{"Deleted: " + set.Name}})
		}),
	}
	cmd.Flags().StringVar(&owner, "owner", "", "the user whose choice it is, by name or id, if several have one with this name")
	return cmd
}
