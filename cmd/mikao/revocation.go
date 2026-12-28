package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"mikao/internal/service"
)

// warnUnrevoked tells about the keys that may still be valid on their
// server, although mikao has deleted them, and returns the addresses of
// their accounts.
func warnUnrevoked(cmd *cobra.Command, results ...service.Revocation) (addresses []string) {
	for _, r := range results {
		if r.Err == nil {
			continue
		}
		addresses = append(addresses, r.Connection.Address())
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), escape(fmt.Sprintf(
			"The old access token of %s may still be valid (%v). Its user can revoke it in Misskey's settings.",
			r.Connection.Address(), r.Err), ""))
	}
	return addresses
}
