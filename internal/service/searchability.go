package service

import (
	"context"

	"mikao/internal/misskey"
)

// Searchability is what the owner has chosen in the settings of the server.
// Without a choice, or if it cannot be found out, only they find the note. It
// is up to the client to send it, as the default of the API is public.
//
// It is sent as well if the server does not tell what it takes: one that does
// not know the parameter ignores it.
func (m misskeyServer) Searchability(ctx context.Context) misskey.Searchability {
	limited, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	takes, err := m.parameters(limited, false)
	if err == nil && takes.Known && !takes.SearchableBy {
		return ""
	}
	if err != nil || !takes.Known {
		return misskey.SearchablePrivate
	}
	limited, cancel = context.WithTimeout(ctx, newServerWait)
	defer cancel()
	me, err := m.Me(limited)
	if err != nil {
		return misskey.SearchablePrivate
	}
	switch me.SearchableBy {
	case misskey.SearchablePublic, misskey.SearchableFollowers, misskey.SearchableReacted:
		return me.SearchableBy
	}
	return misskey.SearchablePrivate
}
