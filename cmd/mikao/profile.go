package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"uuid"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/service"
)

const userArgumentHelp = `<user> is a name, or <name>@<host> for a user of another server than the
account's.`

// findUserName returns the connection to use and the user that an argument
// names.
func (f *accountFlags) findUserName(cmd *cobra.Command, s session, user string) (service.Connection, service.UserName, error) {
	c, err := f.find(cmd.Context(), s)
	if err != nil {
		return c, service.UserName{}, err
	}
	name, err := service.ParseUserName(user, c.Host)
	return c, name, err
}

// userOfAccountCommand returns a command that does something with an account and a
// user.
func userOfAccountCommand(flags *accountFlags, use, short string, run func(*cobra.Command, session, service.Connection, service.UserName) error) *cobra.Command {
	return &cobra.Command{
		Use:   use + " <user> --account <account>",
		Short: short,
		Long:  short + ".\n\n" + userArgumentHelp,
		Args:  cobra.ExactArgs(1),
		RunE: withService(func(cmd *cobra.Command, s session, args []string) error {
			c, name, err := flags.findUserName(cmd, s, args[0])
			if err != nil {
				return err
			}
			return errorOf(c, run(cmd, s, c, name))
		}),
	}
}

func profileCommand() *cobra.Command {
	cmd := group("profile", "Read the profiles of users, their notes, and whom they follow")
	flags := addAccountFlags(cmd)
	addJSONFlag(cmd)
	cmd.AddCommand(
		userOfAccountCommand(flags, "show", "Show a user's profile", showProfile),
		profileNotesCommand(flags),
		profileFollowsCommand(flags, service.ListFollowers, "List who follows a user, the latest first"),
		profileFollowsCommand(flags, service.ListFollowing, "List whom a user follows, the latest first"),
	)
	return cmd
}

func showProfile(cmd *cobra.Command, s session, c service.Connection, name service.UserName) error {
	found, err := s.ReadProfile(cmd.Context(), s.actor, c.ID, name)
	if err != nil {
		return err
	}
	p := api.NewProfile(found)
	text := noteText{words: c.Abilities().Words}
	text.profile(p)
	return presentText(cmd, p, text.String())
}

func profileNotesCommand(flags *accountFlags) *cobra.Command {
	var request service.NotesRequest
	var withReplies bool
	cmd := userOfAccountCommand(flags, "notes", "Show the notes of a user, the newest first",
		func(cmd *cobra.Command, s session, c service.Connection, name service.UserName) error {
			found, err := s.ReadUserNotes(cmd.Context(), s.actor, c.ID, service.UserRef{Name: name}, withReplies, request)
			if err != nil {
				return notesInputError(err)
			}
			return presentNotePage(cmd, c, api.NewNotePage(found), request)
		})
	addNotesFlags(cmd, &request)
	cmd.Flags().BoolVar(&withReplies, "replies", false, "include replies to others")
	return cmd
}

func profileFollowsCommand(flags *accountFlags, list service.FollowList, short string) *cobra.Command {
	var request service.PageRequest
	cmd := userOfAccountCommand(flags, string(list), short,
		func(cmd *cobra.Command, s session, c service.Connection, name service.UserName) error {
			page, err := s.ReadFollows(cmd.Context(), s.actor, c.ID, service.UserRef{Name: name}, list, request)
			if err != nil {
				return err
			}
			shown := api.NewPage(page, api.NewListedUser)
			rows := [][]string{{"USER", "NAME", "RELATION"}}
			for _, u := range shown.Items {
				rows = append(rows, []string{acct(u.User), u.User.Name, strings.Join(relationWords(u.Relation), ", ")})
			}
			return presentPage(cmd, shown, rows, page.Next)
		})
	addUsersPageFlags(cmd, &request)
	return cmd
}

// addUsersPageFlags is addPageFlags for a list that Misskey pages.
func addUsersPageFlags(cmd *cobra.Command, request *service.PageRequest) {
	cmd.Flags().StringVar(&request.After, "after", "", "continue a list where the page before ended")
	cmd.Flags().IntVar(&request.Limit, "limit", service.DefaultNotes,
		fmt.Sprintf("how many to print, up to %d", service.MaxNotes))
}

func followCommand() *cobra.Command {
	flags := &accountFlags{}
	cmd := userOfAccountCommand(flags, "follow", "Follow a user, or ask to if they approve their followers",
		func(cmd *cobra.Command, s session, c service.Connection, name service.UserName) error {
			after, err := s.Follow(cmd.Context(), s.actor, c.ID, service.UserRef{Name: name})
			if err != nil {
				return err
			}
			return presentFollowChange(cmd, c, name, after)
		})
	cmd.Long += "\n\nMisskey allows 100 calls an hour, and as many to unfollow. Mastodon allows to\n" +
		"follow 400 users a day."
	flags.add(cmd)
	addJSONFlag(cmd)
	return cmd
}

func unfollowCommand() *cobra.Command {
	var yes bool
	flags := &accountFlags{}
	cmd := userOfAccountCommand(flags, "unfollow", "Stop following a user, or take back the request to",
		func(cmd *cobra.Command, s session, c service.Connection, name service.UserName) error {
			err := confirmUnless(yes, cmd, "to unfollow", fmt.Sprintf("Have %s no longer follow %s?", c.Address(), name))
			if err != nil {
				return err
			}
			user := service.UserRef{Name: name}
			after, err := s.Unfollow(cmd.Context(), s.actor, c.ID, user)
			if err != nil {
				return err
			}
			if after != nil && after.User.HasPendingRequestFromMe {
				after, err = s.CancelFollowRequest(cmd.Context(), s.actor, c.ID, service.UserRef{ID: after.User.ID})
				if err != nil {
					return err
				}
				if after != nil && after.User.IsFollowing != nil && *after.User.IsFollowing {
					return errAcceptedMeanwhile
				}
			}
			return presentFollowChange(cmd, c, name, after)
		})
	cmd.Long += "\n\nIt asks first; without a terminal it needs --yes."
	flags.add(cmd)
	addYesFlag(cmd, &yes)
	addJSONFlag(cmd)
	return cmd
}

var errAcceptedMeanwhile = errors.New("the user has just accepted the request, so the account follows them now; unfollow them again")

// presentFollowChange says how the account and the user stand after a
// change.
func presentFollowChange(cmd *cobra.Command, c service.Connection, name service.UserName, after *service.Profile) error {
	change := api.NewFollowChange(after)
	says := "Done, but the profile could not be read to see the result."
	if p := change.Profile; p != nil && p.Relation != nil {
		switch {
		case p.Relation.Following:
			says = fmt.Sprintf("%s follows %s.", c.Address(), name)
		case p.Relation.Requested:
			says = fmt.Sprintf("%s has asked to follow %s, who has not answered yet.", c.Address(), name)
		default:
			says = fmt.Sprintf("%s does not follow %s.", c.Address(), name)
		}
	}
	return presentText(cmd, change, escape(says, "")+"\n")
}

func followRequestsCommand() *cobra.Command {
	cmd := group("follow-requests", "Answer those who ask to follow an account")
	flags := addAccountFlags(cmd)
	addJSONFlag(cmd)
	cmd.AddCommand(
		followRequestsListCommand(flags),
		answerCommand(flags, "accept", "Let a user follow the account", true, (*service.Service).AcceptFollowRequest),
		answerCommand(flags, "reject", "Turn down a user's request to follow the account", false, (*service.Service).RejectFollowRequest),
	)
	return cmd
}

func followRequestsListCommand(flags *accountFlags) *cobra.Command {
	var request service.PageRequest
	cmd := &cobra.Command{
		Use:   "list --account <account>",
		Short: "List who asks to follow the account, the latest first",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			c, err := flags.find(cmd.Context(), s)
			if err != nil {
				return err
			}
			page, err := s.ReadFollowRequests(cmd.Context(), s.actor, c.ID, request)
			if err != nil {
				return errorOf(c, err)
			}
			shown := api.NewPage(page, api.NewFollowRequest)
			rows := [][]string{{"USER", "NAME"}}
			for _, r := range shown.Items {
				rows = append(rows, []string{acct(r.User), r.User.Name})
			}
			return presentPage(cmd, shown, rows, page.Next)
		}),
	}
	addUsersPageFlags(cmd, &request)
	return cmd
}

func answerCommand(flags *accountFlags, use, short string, accept bool, send func(*service.Service, context.Context, service.Actor, uuid.UUID, service.UserRef) error) *cobra.Command {
	return userOfAccountCommand(flags, use, short, func(cmd *cobra.Command, s session, c service.Connection, name service.UserName) error {
		if err := send(s.Service, cmd.Context(), s.actor, c.ID, service.UserRef{Name: name}); err != nil {
			return err
		}
		says := "rejected "
		if accept {
			says = "accepted "
		}
		return present(cmd, api.NewAnsweredRequest(name, accept), [][]string{{says + name.String()}})
	})
}

// profile writes a profile. What strangers wrote is indented below a title,
// so that it cannot pass for what mikao says.
func (t *noteText) profile(p api.Profile) {
	name := acct(p.User)
	if p.User.Name != "" {
		name = p.User.Name + " (" + name + ")"
	}
	t.line(name)
	t.indented(func() {
		t.line("ID: " + p.User.ID)
		for _, fact := range []struct {
			holds bool
			text  string
		}{
			{p.Self, "It is the account itself."},
			{p.FollowRequests, `Somebody asks to follow it; "mikao follow-requests list" shows who.`},
			{p.Suspended, "The server has suspended the user."},
			{p.User.IsBot, "It is a bot."},
			{p.Locked, "The user approves who follows them."},
			{p.Moved && p.MovedTo == nil, "The user has moved to another account."},
		} {
			if fact.holds {
				t.line(fact.text)
			}
		}
		if p.MovedTo != nil {
			t.line("The user has moved to " + acct(*p.MovedTo))
		}
		if words := relationWords(p.Relation); len(words) > 0 {
			t.line("Relation: " + strings.Join(words, ", "))
		}
		t.line(t.word("Notes") + ": " + strconv.Itoa(p.NotesCount))
		t.line("Followers: " + visibleCount(p.FollowersCount))
		t.line("Following: " + visibleCount(p.FollowingCount))
		if p.CreatedAt != nil {
			what := "Registered: "
			if p.User.Host != "" {
				what = "Known to the server since: "
			}
			t.line(what + formatTime(*p.CreatedAt))
		}
		if p.Address != "" {
			t.line("On other servers: @" + p.Address)
		}
		if p.URL != "" {
			t.line("Page: " + p.URL)
		}
		if p.SettingsURL != "" {
			t.line("Edit it at: " + p.SettingsURL)
		}
		t.titled("Birthday", p.Birthday)
		t.titled("Location", p.Location)
		t.titled("Description", p.Description)
		for _, f := range p.Fields {
			title := "Field"
			if f.VerifiedAt != nil {
				title = "Field, whose page names the user, too, says the server"
			}
			t.titled(title, f.Name+"\n"+f.Value)
		}
	})
}

func (t *noteText) titled(title, text string) {
	if text == "" {
		return
	}
	t.line(title + ":")
	t.indented(func() {
		for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			t.line(line)
		}
	})
}

func visibleCount(n *int) string {
	if n == nil {
		return "hidden"
	}
	return strconv.Itoa(*n)
}

// relationWords says how the account and a user stand.
func relationWords(r *api.Relation) []string {
	if r == nil {
		return nil
	}
	var words []string
	for _, w := range []struct {
		holds bool
		text  string
	}{
		{r.Following, "followed by the account"},
		{r.Requested, "the account asks to follow"},
		{r.Followed, "follows the account"},
		{r.Requests, "asks to follow the account"},
		{r.Blocking, "blocked by the account"},
		{r.Blocked, "blocks the account"},
		{r.Muted, "muted by the account"},
		{r.ServerBlocked, "on a server that the account blocks"},
	} {
		if w.holds {
			words = append(words, w.text)
		}
	}
	return words
}
