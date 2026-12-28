package misskey

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

// needed are the endpoints that mikao calls. Not all releases and forks of
// Misskey have them.
var needed = []string{
	"drive/files/create",
	"drive/files/delete", // to check a permission, like the next two
	"i/notifications-grouped",
	"notifications/create",
	"drive/files/update",
	"emojis",
	"following/create",
	"following/delete",
	"following/requests/accept",
	"following/requests/cancel",
	"following/requests/list",
	"following/requests/reject",
	"i",
	"i/notifications",
	"i/revoke-token",
	"meta",
	"notes/children",
	"notes/conversation",
	"notes/create",
	"notes/delete",
	"notes/global-timeline",
	"notes/hybrid-timeline",
	"notes/local-timeline",
	"notes/polls/vote",
	"notes/reactions/create",
	"notes/reactions/delete",
	"notes/show",
	"notes/timeline",
	"notifications/mark-all-as-read",
	"users/followers",
	"users/following",
	"users/notes",
	"users/show",
}

const endpointList = "endpoints"

// MissingEndpoints returns the endpoints that mikao needs and the server does
// not have. It needs no key. An error means that the server does not say.
func (c *Client) MissingEndpoints(ctx context.Context) ([]string, error) {
	var missing []string
	err := c.do(ctx, request{endpoint: endpointList, list: true, anonymous: true, decode: func(data []byte) error {
		var names []string
		if err := json.Unmarshal(data, &names); err != nil {
			return decodeError(err)
		}
		// A list that is not of all endpoints says nothing.
		if !slices.Contains(names, endpointList) {
			return errors.New("the answer is not a list of all endpoints")
		}
		for _, name := range needed {
			if !slices.Contains(names, name) {
				missing = append(missing, name)
			}
		}
		return nil
	}})
	return missing, err
}

// KeysRevokeThemselves reports whether RevokeKey works on the server. On some
// it takes a login token, which mikao never has. An error means that the
// server does not say. It needs no key, and changes nothing.
func (c *Client) KeysRevokeThemselves(ctx context.Context) (bool, error) {
	// Without a key and a parameter there is nothing to revoke. Whether an
	// access token may call this at all is checked before both.
	err := c.do(ctx, request{endpoint: "i/revoke-token", anonymous: true})
	var e *Error
	if errors.As(err, &e) {
		switch e.Code {
		case "INVALID_PARAM":
			return true, nil
		case "ACCESS_DENIED":
			return false, nil
		}
	}
	if err == nil {
		err = &Error{Endpoint: "i/revoke-token", Kind: ErrNotMisskey, Detail: "it accepts a call without parameters"}
	}
	return false, err
}
