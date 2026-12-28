package misskey

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Permission is something a key allows.
type Permission string

// Values returns Permissions as text, for the TypeScript of the pages.
func (Permission) Values() []string {
	values := make([]string, 0, len(Permissions))
	for _, p := range Permissions {
		values = append(values, string(p))
	}
	return values
}

// Permissions are all that mikao uses.
var Permissions = []Permission{
	"read:account",
	"read:following",
	"read:notifications",
	"write:drive",
	"write:following",
	"write:notes",
	"write:notifications",
	"write:reactions",
	"write:votes",
}

// probes has a call for each permission that changes nothing, because it
// lacks a parameter the endpoint cannot act without or only reads. Misskey checks the
// permission before the parameters.
var probes = map[Permission]request{
	"read:account": {endpoint: "i", decode: func(data []byte) error {
		_, err := decodeOne[Me](data)
		return err
	}},
	"read:following":     {endpoint: "following/requests/list", params: map[string]int{"limit": 0}},
	"read:notifications": {endpoint: "i/notifications-grouped", params: map[string]any{"limit": 0, "markAsRead": false}},
	"write:drive":        {endpoint: "drive/files/delete"},
	// This one has no limit and also works for accounts that moved.
	"write:following":     {endpoint: "following/requests/accept"},
	"write:notes":         {endpoint: "notes/delete"},
	"write:notifications": {endpoint: "notifications/create"},
	"write:reactions":     {endpoint: "notes/reactions/create"},
	"write:votes":         {endpoint: "notes/polls/vote"},
}

// KeyPermissions tells which of Permissions a key has.
type KeyPermissions struct {
	Granted []Permission
	Missing []Permission
	// Unknown could not be found out: Misskey checks its limits and
	// whether the account has moved first.
	Unknown []Permission
}

const (
	probeAttempts = 3
	maxProbeWait  = 3 * time.Second
)

// CheckPermissions finds out which permissions the key has by trying
// them. The calls count against the account's limits, the tightest being
// one a second and ten a minute, so it waits up to a few seconds and is
// not for frequent use. It fails if the key as such does not work.
func (c *Client) CheckPermissions(ctx context.Context) (KeyPermissions, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	errs := make([]error, len(Permissions))
	var wg sync.WaitGroup
	for i, p := range Permissions {
		wg.Go(func() {
			errs[i] = c.probe(ctx, probes[p])
			if !tells(errs[i]) {
				cancel(errs[i]) // keeps the first one
			}
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		var e *Error
		if !errors.As(err, &e) {
			// The caller's context ended, not a probe.
			err = &Error{Endpoint: "i", Kind: err, Detail: "while the permissions were checked"}
		}
		return KeyPermissions{}, err
	}

	var k KeyPermissions
	for i, p := range Permissions {
		var e *Error
		switch errors.As(errs[i], &e); {
		case e == nil || e.Code == "INVALID_PARAM":
			k.Granted = append(k.Granted, p)
		case errors.Is(e, ErrPermissionMissing):
			k.Missing = append(k.Missing, p)
		default:
			k.Unknown = append(k.Unknown, p)
		}
	}
	return k, nil
}

func (c *Client) probe(ctx context.Context, r request) error {
	r.impatient = true // It has a patience of its own.
	for attempt := 1; ; attempt++ {
		err := c.do(ctx, r)
		var e *Error
		if attempt == probeAttempts || !errors.As(err, &e) || !errors.Is(e, ErrRateLimited) ||
			e.RetryAfter == 0 || e.RetryAfter > maxProbeWait || sleep(ctx, e.RetryAfter) != nil {
			return err
		}
	}
}

// tells reports whether the result of a probe concerns only its own
// permission, rather than the key, the account or the server.
func tells(err error) bool {
	if err == nil {
		return true
	}
	for _, kind := range []error{ErrPermissionMissing, ErrRefused, ErrRateLimited, ErrAccountMoved} {
		if errors.Is(err, kind) {
			return true
		}
	}
	return false
}
