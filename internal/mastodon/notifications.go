package mastodon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// Notification tells the account of something. Which fields are set depends
// on Type. One that cannot be understood is nil, and the rest is there: that
// something has happened should not get lost.
type Notification struct {
	ID        string
	Type      string // such as "favourite"; Mastodon adds types over time
	CreatedAt time.Time
	// Account is who caused it. For what nobody has, such as a warning by
	// moderators, it is the account itself.
	Account *Account
	// Status is the post it is about. For a boost, that is the original.
	Status     *Status
	Event      *SeveranceEvent    // severed_relationships
	Warning    *ModerationWarning // moderation_warning
	Report     *Report            // admin.report
	Collection *Collection        // added_to_collection, collection_update
	// Fallback is what Mastodon says, in the language of the account, of a
	// type that is not in knownTypes. Older types have none.
	Fallback *Fallback
}

// SeveranceEvent has ended follows at once.
type SeveranceEvent struct {
	Type       string `json:"type"`        // "domain_block", "user_domain_block" or "account_suspension"
	TargetName string `json:"target_name"` // a server or a user
}

// ModerationWarning is what moderators have done to the account, and say.
type ModerationWarning struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Text   string `json:"text"`
}

// Report is a report to the moderators of the server.
type Report struct {
	ID            string   `json:"id"`
	Comment       string   `json:"comment"`
	TargetAccount *Account `json:"target_account"`
}

// Collection is a list of users that somebody publishes.
type Collection struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Fallback describes a notification for programs that do not know its type.
type Fallback struct {
	TitleHTML string `json:"title"`
}

func (n Notification) valid() bool { return isID(n.ID) && n.Type != "" }

// UnmarshalJSON reads each part on its own; see Notification.
func (n *Notification) UnmarshalJSON(data []byte) error {
	var parts struct {
		ID         string          `json:"id"`
		Type       string          `json:"type"`
		CreatedAt  time.Time       `json:"created_at"`
		Account    json.RawMessage `json:"account"`
		Status     json.RawMessage `json:"status"`
		Event      json.RawMessage `json:"event"`
		Warning    json.RawMessage `json:"moderation_warning"`
		Report     json.RawMessage `json:"report"`
		Collection json.RawMessage `json:"collection"`
		Fallback   json.RawMessage `json:"fallback"`
	}
	if err := json.Unmarshal(data, &parts); err != nil {
		return err
	}
	*n = Notification{
		ID: parts.ID, Type: parts.Type, CreatedAt: parts.CreatedAt,
		Account: part[Account](parts.Account), Status: part[Status](parts.Status),
		Event: part[SeveranceEvent](parts.Event), Warning: part[ModerationWarning](parts.Warning),
		Report: part[Report](parts.Report), Collection: part[Collection](parts.Collection), Fallback: part[Fallback](parts.Fallback),
	}
	if n.Report != nil && n.Report.TargetAccount != nil && !n.Report.TargetAccount.valid() {
		n.Report.TargetAccount = nil
	}
	return nil
}

// part reads a part of an answer, or returns nil if it is missing or not as
// it should be.
func part[T any](data json.RawMessage) *T {
	var v *T
	if len(data) == 0 || json.Unmarshal(data, &v) != nil || v == nil {
		return nil
	}
	if e, ok := any(*v).(element); ok && !e.valid() {
		return nil
	}
	return v
}

// knownTypes are those for which the server need not send a Fallback. It
// never does for the types that Mastodon has always had.
var knownTypes = []string{
	"severed_relationships", "moderation_warning", "admin.sign_up", "admin.report", "added_to_collection", "collection_update",
}

// Notifications returns those of the account. It leaves out what the account
// has the server hold back; see HeldBack. It gives no more than 80.
func (c *Client) Notifications(ctx context.Context, p Paging) (Page[Notification], error) {
	q := p.query()
	q["supported_types[]"] = knownTypes
	return readPage[Notification](ctx, c, request{path: "/api/v1/notifications", query: q})
}

type unreadCount struct {
	Count *int `json:"count"`
}

func (u unreadCount) valid() bool { return u.Count != nil }

// UnreadNotifications counts the notifications after the marker, up to 100. The
// same are left out as from Notifications.
func (c *Client) UnreadNotifications(ctx context.Context) (int, error) {
	found, err := readOne[unreadCount](ctx, c, request{path: "/api/v1/notifications/unread_count"})
	if err != nil {
		return 0, err
	}
	return *found.Count, nil
}

// HeldBack counts what the server keeps apart until the account decides about
// those who caused it: mentions and quotes.
type HeldBack struct {
	Users         int
	Notifications int
	// Others means that the settings of the account hold back other kinds too,
	// such as follows and favourites, by users whom it does not follow, new
	// ones or the like. Mastodon does not say how many. Limited users are not
	// considered: they are held back by default.
	Others bool
}

type notificationPolicy struct {
	NotFollowing string `json:"for_not_following"`
	NotFollowers string `json:"for_not_followers"`
	NewAccounts  string `json:"for_new_accounts"`
	Bots         string `json:"for_bots"`
	Summary      *struct {
		Requests      int `json:"pending_requests_count"`
		Notifications int `json:"pending_notifications_count"`
	} `json:"summary"`
}

func (p notificationPolicy) valid() bool { return p.Summary != nil }

// HeldBack returns how much is held back.
func (c *Client) HeldBack(ctx context.Context) (HeldBack, error) {
	found, err := readOne[notificationPolicy](ctx, c, request{path: "/api/v2/notifications/policy"})
	if err != nil {
		return HeldBack{}, err
	}
	return HeldBack{
		Users: found.Summary.Requests, Notifications: found.Summary.Notifications,
		Others: slices.Contains([]string{found.NotFollowing, found.NotFollowers, found.NewAccounts, found.Bots}, "filter"),
	}, nil
}

type markers struct {
	Notifications *struct {
		LastReadID string `json:"last_read_id"`
	} `json:"notifications"`
}

func (m markers) valid() bool { return m.Notifications == nil || isID(m.Notifications.LastReadID) }

// newMarkers is the answer to a change, which has what was changed.
type newMarkers struct{ markers }

func (m newMarkers) valid() bool { return m.Notifications != nil && m.markers.valid() }

// NotificationMarker returns the id of the last notification that counts as
// read, which need not exist any more. It is empty if no program has set it
// yet.
func (c *Client) NotificationMarker(ctx context.Context) (string, error) {
	found, err := readOne[markers](ctx, c, request{path: "/api/v1/markers", query: url.Values{"timeline[]": {"notifications"}}})
	if err != nil || found.Notifications == nil {
		return "", err
	}
	return found.Notifications.LastReadID, nil
}

// SetNotificationMarker makes the notifications up to the one with an id read,
// and all others unread: it can also go back. All programs of the account
// share the marker. An ErrRefused with the status 409 means that another one
// was setting it at that moment, and that this changed nothing.
//
// It takes the scope write:statuses, and not write:notifications.
func (c *Client) SetNotificationMarker(ctx context.Context, id string) error {
	r := request{method: http.MethodPost, path: "/api/v1/markers", change: true, form: url.Values{"notifications[last_read_id]": {id}}}
	if !isID(id) {
		return &Error{Call: r.call(), Kind: ErrNotFound, Detail: "this is no id; nothing was sent"}
	}
	_, err := readOne[newMarkers](ctx, c, r)
	return err
}
