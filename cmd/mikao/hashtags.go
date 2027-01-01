package main

import (
	"strconv"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/service"
)

func hashtagsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hashtags --account <account>",
		Short: "Show the hashtags that are popular on an account's server",
		Long: "Show up to 10 hashtags that many use at the time on an account's server, the\n" +
			"most popular first. The server chooses them, and there can be none. The answer\n" +
			"can be 5 minutes old.",
		Args: cobra.NoArgs,
	}
	flags := addAccountFlags(cmd)
	addJSONFlag(cmd)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, _ []string) error {
		c, err := flags.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		found, err := s.PopularHashtags(cmd.Context(), s.actor, c.ID)
		if err != nil {
			return err
		}
		shown := api.NewHashtags(found)
		rows := [][]string{{"HASHTAG", "USERS"}}
		for _, tag := range shown.Items {
			rows = append(rows, []string{"#" + tag.Name, strconv.Itoa(tag.Users)})
		}
		return present(cmd, shown, rows)
	})
	return cmd
}

func hashtagCommand() *cobra.Command {
	var request service.NotesRequest
	cmd := &cobra.Command{
		Use:   "hashtag <name> --account <account>",
		Short: "Show the notes with a hashtag, the newest first",
		Long: "Show the notes with a hashtag that the account's server knows, the newest first.\n" +
			"Shells take \"#\" for the beginning of a comment, so the name needs none.",
		Args: cobra.ExactArgs(1),
	}
	flags := addAccountFlags(cmd)
	addNotesFlags(cmd, &request)
	addJSONFlag(cmd)
	cmd.RunE = withService(func(cmd *cobra.Command, s session, args []string) error {
		c, err := flags.find(cmd.Context(), s)
		if err != nil {
			return err
		}
		found, err := s.ReadHashtag(cmd.Context(), s.actor, c.ID, args[0], request)
		if err != nil {
			return notesInputError(err)
		}
		return presentNotePage(cmd, c, api.NewNotePage(found), request)
	})
	return cmd
}
