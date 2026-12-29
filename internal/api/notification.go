package api

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/service"
)

// NotificationType is a misskey.NotificationType, or NotificationOther for
// one that mikao does not know.
type NotificationType string

// NotificationOther stands for all types that mikao does not know.
const NotificationOther NotificationType = "other"

// Values returns the types as text, for the TypeScript of the pages.
func (NotificationType) Values() []string {
	var values []string
	for _, t := range slices.Concat(misskey.NotificationTypes, misskey.ExtraNotificationTypes) {
		values = append(values, string(t))
	}
	return append(values, string(NotificationOther))
}

// Notification is a notification, or several similar ones: reactions to
// one note, or renotes of one. All text in it is written by strangers.
type Notification struct {
	// ID and CreatedAt are those of the newest one.
	ID        string           `json:"id"`
	CreatedAt time.Time        `json:"createdAt"`
	Type      NotificationType `json:"type"`
	// MisskeyType is what the server calls the type.
	MisskeyType string `json:"misskeyType"`
	// By has who caused it, the newest first. It is empty if that is nobody
	// or unknown.
	By []NotificationUser `json:"by"`
	// Note is the note it is about: the new one for a reply, a mention or a
	// quote, and the original for a reaction or renote. It is null if there
	// is none.
	Note *Note `json:"note"`
	// Subject names what it is about: a role, a chat room, an achievement
	// and what was exported, both as Misskey calls them, or the header that
	// an app gave. It may be empty.
	Subject string `json:"subject"`
	// Text is what an app says, or somebody who accepted a follow request.
	Text string `json:"text"`
	// URL is a page of the account's server with more about it. Misskey has
	// none.
	URL string `json:"url,omitzero"`
}

// NotificationUser is a user who caused a notification.
type NotificationUser struct {
	User MisskeyUser `json:"user"`
	// Reaction and ReactionURL are like Reaction.Reaction and URL. They are
	// empty if it is not about a reaction.
	Reaction    string `json:"reaction"`
	ReactionURL string `json:"reactionUrl"`
}

// NotificationPage is a part of the notifications of an account.
type NotificationPage struct {
	// Items has the newest first.
	Items []Notification `json:"items"`
	// Next asks for the older ones after these. It is null if there are
	// none.
	Next *string `json:"next"`
	// Newest is what to name as seen to mark them as read, or null without
	// any.
	Newest *string `json:"newest"`
	// Unread is how many the account has not read. It is null if this is
	// not known, and on all but the first page.
	Unread *int `json:"unread"`
	// FollowRequests is whether somebody waits for an answer to a request to
	// follow the account. It is null whenever Unread is.
	FollowRequests *bool `json:"followRequests"`
	// HeldBack is only on the first page, and only for servers that hold some
	// back.
	HeldBack *HeldBack `json:"heldBack,omitzero"`
}

// HeldBack are notifications that the server keeps apart, by the settings of
// the account, until its user decides about those who caused them. They are
// neither in lists nor counted as unread.
type HeldBack struct {
	// Users is how many caused them, and Notifications how many there are.
	// Both are null if the server did not say.
	Users         *int `json:"users"`
	Notifications *int `json:"notifications"`
	// Others means that the account has the server hold back other kinds as
	// well, such as follows and favourites, of which it never says how many.
	Others bool `json:"others"`
	// URL is the page of the server that shows them.
	URL string `json:"url"`
}

// ReadMark is the answer to the wish to mark notifications as read.
type ReadMark struct {
	// Marked is false if there were newer ones than was said. All stay
	// unread then.
	Marked bool `json:"marked"`
	// Newer has those that are newer. If Marked is true, they came at the
	// same time, and may be read or not.
	Newer NotificationPage `json:"newer"`
	// Unchecked is true if they were marked, but the server failed to say
	// whether others came at the same time.
	Unchecked bool `json:"unchecked"`
}

// UnreadCounts has the numbers of unread notifications of one's accounts.
type UnreadCounts struct {
	Accounts []UnreadCount `json:"accounts"`
}

// UnreadCount is the number of one account.
type UnreadCount struct {
	ID      string `json:"id"` // of the connection
	Account string `json:"account"`
	// Unread is null if it is not known at the moment.
	Unread *int `json:"unread"`
	// FollowRequests is like that of NotificationPage.
	FollowRequests *bool `json:"followRequests"`
}

// NewNotification presents what internal/service returned.
func NewNotification(g service.NotificationGroup) Notification {
	n := g.Members[0]
	result := Notification{
		ID: n.ID, CreatedAt: n.CreatedAt.UTC(), Type: NotificationType(n.Type), MisskeyType: string(n.Type),
		By: []NotificationUser{}, Text: cmp.Or(n.Message, n.Body),
		Subject: cmp.Or(n.Role.Name, n.Invitation.Room.Name, n.Achievement, n.ExportedEntity, n.Header),
	}
	known := slices.Contains(misskey.NotificationTypes, n.Type)
	if n.Extra != nil {
		known = known || slices.Contains(misskey.ExtraNotificationTypes, n.Type)
		result.MisskeyType, result.URL = cmp.Or(n.Extra.Name, result.MisskeyType), n.Extra.URL
		result.Subject, result.Text = cmp.Or(n.Extra.Subject, result.Subject), cmp.Or(n.Extra.Text, result.Text)
	}
	if !known {
		result.Type = NotificationOther
	}
	var emojis map[string]string
	if n.Note != nil {
		emojis = n.Note.ReactionEmojis
		note := NewNote(*n.Note)
		if n.Type == misskey.NotificationRenote && n.Note.Renote != nil {
			note = newNote(*n.Note.Renote, 1)
		}
		result.Note = &note
	}
	for _, member := range g.Members {
		if member.User == nil {
			continue
		}
		by := NotificationUser{User: NewMisskeyUser(*member.User), Reaction: member.Reaction}
		if strings.HasPrefix(by.Reaction, ":") {
			by.ReactionURL = cmp.Or(g.ReactionURLs[by.Reaction], emojis[strings.Trim(by.Reaction, ":")])
		}
		result.By = append(result.By, by)
	}
	return result
}

// NewNotificationPage presents a part of the notifications.
func NewNotificationPage(page service.NotificationPage) NotificationPage {
	result := NotificationPage{
		Items: make([]Notification, 0, len(page.Groups)),
		Next:  optional(page.Older), Newest: optional(page.Newest), Unread: page.Unread,
		FollowRequests: page.FollowRequests,
	}
	if held := page.HeldBack; held != nil {
		result.HeldBack = &HeldBack{held.Users, held.Notifications, held.Others, held.URL}
	}
	for _, g := range page.Groups {
		result.Items = append(result.Items, NewNotification(g))
	}
	return result
}

// NewReadMark presents the answer to marking as read.
func NewReadMark(m service.ReadMark) ReadMark {
	return ReadMark{Marked: m.Marked, Newer: NewNotificationPage(m.Newer), Unchecked: m.Unchecked}
}

// NewUnreadCounts presents the numbers of unread notifications.
func NewUnreadCounts(counts []service.Unread) UnreadCounts {
	result := UnreadCounts{Accounts: make([]UnreadCount, 0, len(counts))}
	for _, c := range counts {
		result.Accounts = append(result.Accounts, UnreadCount{c.Connection.ID.String(), c.Connection.Address(), c.Count, c.FollowRequests})
	}
	return result
}
