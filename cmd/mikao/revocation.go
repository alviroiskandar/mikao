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
		where := "Misskey's settings"
		if r.Connection.Software == service.SoftwareMastodon {
			where = "the settings of the server"
		}
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), escape(fmt.Sprintf(
			"The old access token of %s may still be valid (%v). Its user can revoke it in %s.",
			r.Connection.Address(), r.Err, where), ""))
	}
	return addresses
}

// warnKeyEnd tells on standard error if a key stays valid when mikao gives
// it up, or may do so. It is for before somebody hands over or gives up one.
func warnKeyEnd(cmd *cobra.Command, end service.KeyEnd) {
	switch end {
	case service.KeyStays:
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "The server does not let mikao revoke access tokens. One that mikao gives up\n"+
			"stays valid until its user deletes it in the settings of the server.")
	case service.KeyEndUnsure:
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "The server does not say whether mikao can revoke access tokens there. One that\n"+
			"mikao gives up may stay valid until its user deletes it in the settings of the\nserver.")
	}
}
