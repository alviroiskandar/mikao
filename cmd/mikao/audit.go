package main

import (
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"mikao/internal/api"
	"mikao/internal/service"
)

func auditCommand() *cobra.Command {
	cmd := group("audit", "Read the audit log", auditListCommand())
	addJSONFlag(cmd)
	return cmd
}

func auditListCommand() *cobra.Command {
	var request service.PageRequest
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List who did what, the latest first",
		Args:  cobra.NoArgs,
		RunE: withService(func(cmd *cobra.Command, s session, _ []string) error {
			page, err := s.ListAudit(cmd.Context(), s.actor, request)
			if err != nil {
				return err
			}
			// The kind tells the mikao user root from the system's.
			rows := [][]string{{"TIME", "KIND", "ACTOR", "ACTION", "SUBJECT", "DETAILS"}}
			for _, entry := range page.Items {
				rows = append(rows, []string{
					formatTime(entry.At), string(entry.ActorKind), entry.ActorName,
					string(entry.Action), entry.SubjectName, formatDetails(entry.Details),
				})
			}
			return presentPage(cmd, api.NewPage(page, api.NewAuditEntry), rows, page.Next)
		}),
	}
	addPageFlags(cmd, &request)
	return cmd
}

func formatDetails(details service.Details) string {
	var parts []string
	for _, key := range slices.Sorted(maps.Keys(details)) {
		parts = append(parts, key+"="+details[key])
	}
	return strings.Join(parts, " ")
}
