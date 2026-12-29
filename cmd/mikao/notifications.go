package main

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/service"
)

func notificationsCommand() *cobra.Command {
	var (
		request service.NotificationsRequest
		follow  bool
	)
	cmd := &cobra.Command{
		Use:   "notifications --account <account>",
		Short: "Show notifications, the newest first",
		Long: "Show the notifications of an account, the newest first. They stay unread;\n" +
			"\"mikao notifications mark-read\" marks them. Mastodon counts unread ones up to 100.\n\n" + followHelp("notifications"),
		Args: cobra.NoArgs,
	}
	flags := addAccountFlags(cmd)
	addJSONFlag(cmd)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, _ []string) error {
		c, err := flags.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		if follow {
			return followNotifications(cmd, s, c)
		}
		found, err := s.ReadNotifications(cmd.Context(), s.actor, c.ID, request)
		var input *service.InputError
		if errors.As(err, &input) && input.Field == "until" {
			input.Field = "after" // what the option is called
		}
		if err != nil {
			return err
		}
		page := api.NewNotificationPage(found)
		text := noteText{words: c.Abilities().Words}
		text.notifications(page.Items)
		if err := presentText(cmd, page, text.String()); err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON && page.Unread != nil {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Unread:", *page.Unread)
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON {
			_, _ = fmt.Fprint(cmd.ErrOrStderr(), heldBack(page.HeldBack))
		}
		presentNext(cmd, "--after", page.Next)
		return nil
	})
	cmd.Flags().StringVar(&request.Until, "after", "", "continue where the page before ended, with older ones")
	cmd.Flags().IntVar(&request.Limit, "limit", service.DefaultNotifications,
		fmt.Sprintf("how many to print, up to %d; similar ones are joined", service.MaxNotifications))
	addFollowFlag(cmd, &follow)
	cmd.AddCommand(markReadCommand(flags))
	return cmd
}

// heldBack tells of what the list lacks, or nothing.
func heldBack(held *api.HeldBack) string {
	switch {
	case held == nil:
		return ""
	case held.Users == nil || held.Notifications == nil:
		return "The server did not say whether it holds some back. It would show them here: " + held.URL + "\n"
	}
	var says string
	if *held.Users > 0 {
		says = fmt.Sprintf("The server holds back some that are not listed: %d, from %d users. It shows them here: %s\n", *held.Notifications, *held.Users, held.URL)
	}
	if held.Others {
		says += "By the settings of the account, it also holds back other kinds, such as follows and favourites. It does not say how many.\n"
	}
	return says
}

func markReadCommand(flags *accountFlags) *cobra.Command {
	var seen string
	cmd := &cobra.Command{
		Use:   "mark-read --account <account>",
		Short: "Mark all notifications as read",
		Long: "Mark all notifications of an account as read. Misskey cannot do that for a part\n" +
			"of them. With --seen, nothing is marked if there are newer ones than that. On a\n" +
			"Mastodon server, this moves the marker that other programs use too, never back.",
		Args: cobra.NoArgs,
	}
	cmd.RunE = withService(func(cmd *cobra.Command, s session, _ []string) error {
		var newest *string
		if cmd.Flags().Changed("seen") {
			if seen == "" { // It may come from a variable that is not set.
				return usageError("--seen is empty")
			}
			newest = &seen
		}
		c, err := flags.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		found, err := s.MarkNotificationsRead(cmd.Context(), s.actor, c.ID, newest)
		if err != nil {
			return errorOf(c, err)
		}
		if !found.Marked {
			return errorOf(c, errNewerNotifications)
		}
		mark := api.NewReadMark(found)
		if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON && mark.Unchecked {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "They are marked, but the server did not say whether others arrived at the same time.")
		}
		text := noteText{words: c.Abilities().Words}
		if len(mark.Newer.Items) > 0 {
			text.line("These arrived at the same time and may be marked as read too:")
			text.line("")
			text.notifications(mark.Newer.Items)
		}
		return presentText(cmd, mark, text.String())
	})
	cmd.Flags().StringVar(&seen, "seen", "", "the id of the newest notification that was seen")
	return cmd
}

// notifications writes a list. What is in them stands indented, as strangers
// write it.
func (t *noteText) notifications(items []api.Notification) {
	for i, n := range items {
		if i > 0 {
			t.line("")
		}
		t.line(formatTime(n.CreatedAt) + ", " + t.happened(n))
		t.indented(func() {
			t.line("ID: " + n.ID)
			if n.Text != "" {
				for line := range strings.SplitSeq(strings.ReplaceAll(n.Text, "\r\n", "\n"), "\n") {
					t.line(line)
				}
			}
			if n.URL != "" {
				t.line("More: " + n.URL)
			}
			if n.Note != nil {
				t.note(*n.Note, false)
			}
		})
	}
}

// happened says in words what a notification is about.
func (t *noteText) happened(n api.Notification) string {
	who := "somebody"
	if len(n.By) > 0 {
		var names []string
		for _, by := range n.By {
			name := acct(by.User)
			if by.Reaction != "" && t.words != service.WordsPosts { // There, all are favourites.
				name += " " + by.Reaction
			}
			names = append(names, name)
		}
		who = strings.Join(names, ", ")
	}
	switch n.Type {
	case "note":
		return who + " " + t.word("posted a note")
	case "follow":
		return who + " followed the account"
	case "mention":
		return who + " mentioned the account"
	case "reply":
		return who + " replied"
	case "renote":
		return who + " " + t.word("renoted") + " a " + t.word("note")
	case "quote":
		return who + " quoted a " + t.word("note")
	case "reaction":
		return who + " " + t.word("reacted to") + " a " + t.word("note")
	case "pollEnded":
		return "a poll has ended"
	case "scheduledNotePosted":
		return "a scheduled note was posted"
	case "scheduledNotePostFailed":
		return "a scheduled note could not be posted"
	case "receiveFollowRequest":
		return who + " asks to follow the account"
	case "followRequestAccepted":
		return who + " accepted the follow request"
	case "roleAssigned":
		return "the account was given the role " + n.Subject
	case "chatRoomInvitationReceived":
		return who + " invited the account to the chat room " + n.Subject
	case "achievementEarned":
		return "the account earned the achievement " + n.Subject
	case "exportCompleted":
		return "an export is finished: " + n.Subject
	case "login":
		return "somebody logged in to the account"
	case "createToken":
		return "an access token was made for the account"
	case "app":
		return "an app says: " + n.Subject
	case "test":
		return "a test notification"
	case "edited":
		return who + " edited a " + t.word("note")
	case "quotedEdited":
		return who + " edited a " + t.word("note") + " that the account has quoted"
	case "followsLost":
		return "follows between the account and " + n.Subject + " have ended, as one side was blocked or suspended"
	case "moderationWarning":
		return strings.TrimSuffix("the moderators of the server have warned the account: "+strings.ReplaceAll(n.Subject, "_", " "), ": ")
	case "yearInReview":
		return "the server has put together the year in review"
	case "userSignedUp":
		return who + " signed up on the server"
	case "userReported":
		return who + " reported " + cmp.Or(n.Subject, "somebody")
	case "collected":
		return who + " added the account to the collection " + n.Subject
	case "collectionEdited":
		return who + " edited the collection " + n.Subject + ", which has the account"
	}
	return "something that mikao does not know about: " + n.MisskeyType
}
