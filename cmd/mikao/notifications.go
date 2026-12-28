package main

import (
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
			"\"mikao notifications mark-read\" marks them.\n\n" + followHelp("notifications"),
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
			return followNotifications(cmd, s, c.ID)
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
		var text noteText
		text.notifications(page.Items)
		if err := presentText(cmd, page, text.String()); err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON && page.Unread != nil {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Unread:", *page.Unread)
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

func markReadCommand(flags *accountFlags) *cobra.Command {
	var seen string
	cmd := &cobra.Command{
		Use:   "mark-read --account <account>",
		Short: "Mark all notifications as read",
		Long: "Mark all notifications of an account as read. Misskey cannot do that for a part\n" +
			"of them. With --seen, nothing is marked if there are newer ones than that.",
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
			return err
		}
		if !found.Marked {
			return errNewerNotifications
		}
		mark := api.NewReadMark(found)
		if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON && mark.Unchecked {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "They are marked, but the server did not say whether others arrived at the same time.")
		}
		var text noteText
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
		t.line(formatTime(n.CreatedAt) + ", " + happened(n))
		t.indented(func() {
			t.line("ID: " + n.ID)
			if n.Text != "" {
				for line := range strings.SplitSeq(strings.ReplaceAll(n.Text, "\r\n", "\n"), "\n") {
					t.line(line)
				}
			}
			if n.Note != nil {
				t.note(*n.Note, false)
			}
		})
	}
}

// happened says in words what a notification is about.
func happened(n api.Notification) string {
	who := "somebody"
	if len(n.By) > 0 {
		var names []string
		for _, by := range n.By {
			name := acct(by.User)
			if by.Reaction != "" {
				name += " " + by.Reaction
			}
			names = append(names, name)
		}
		who = strings.Join(names, ", ")
	}
	switch n.Type {
	case "note":
		return who + " posted a note"
	case "follow":
		return who + " followed the account"
	case "mention":
		return who + " mentioned the account"
	case "reply":
		return who + " replied"
	case "renote":
		return who + " renoted a note"
	case "quote":
		return who + " quoted a note"
	case "reaction":
		return who + " reacted to a note"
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
	}
	return "something that mikao does not know about: " + n.MisskeyType
}
