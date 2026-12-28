// Package api defines how mikao presents its data to programs: what
// "mikao --json" prints and the JSON API returns. The names of the fields
// are a promise to scripts, so a change may add some but not rename or
// remove any.
//
// Everything here may be shown to whoever may run the operation behind
// it. Times are in UTC, ids are strings, and lists and maps are never
// null.
package api

import (
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/service"
)

// Page is a part of a list.
type Page[T any] struct {
	Items []T `json:"items"`
	// Next asks for the page after this one. It is null on the last.
	Next *string `json:"next"`
}

// NewPage presents a page whose items convert presents.
func NewPage[From, To any](page service.Page[From], convert func(From) To) Page[To] {
	result := Page[To]{Items: make([]To, 0, len(page.Items))}
	for _, item := range page.Items {
		result.Items = append(result.Items, convert(item))
	}
	if page.Next != "" {
		result.Next = &page.Next
	}
	return result
}

// User is a mikao user.
type User struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Role      authz.Role `json:"role"`
	Disabled  bool       `json:"disabled"`
	CreatedAt time.Time  `json:"createdAt"`
}

// NewUser presents a user.
func NewUser(user service.User) User {
	return User{
		ID:        user.ID.String(),
		Name:      user.Name,
		Role:      user.Role,
		Disabled:  user.Disabled,
		CreatedAt: user.CreatedAt.UTC(),
	}
}

// UserWithPassword is a user whose password has just been made up. It is
// told this once and kept nowhere.
type UserWithPassword struct {
	User
	Password string `json:"password,omitempty"`
}

// NewUserWithPassword presents a user and their new password, which is
// left out if it is empty.
func NewUserWithPassword(user service.User, password string) UserWithPassword {
	return UserWithPassword{NewUser(user), password}
}

// AuditEntry says who did what to whom, with the names as they were then.
type AuditEntry struct {
	ID      string            `json:"id"`
	At      time.Time         `json:"at"`
	Actor   Actor             `json:"actor"`
	Action  service.Action    `json:"action"`
	Subject Subject           `json:"subject"`
	Details map[string]string `json:"details"`
}

// Actor is the party that did something.
type Actor struct {
	Kind service.ActorKind `json:"kind"`
	// ID is null unless a user acted.
	ID *string `json:"id"`
	// Name is the operating system user for the command line.
	Name string `json:"name"`
}

// Subject is what something was done to. The part of the action before
// the dot says what it is.
type Subject struct {
	// ID is null for something that has no id.
	ID   *string `json:"id"`
	Name string  `json:"name"`
}

// NewAuditEntry presents an entry of the audit log.
func NewAuditEntry(entry service.AuditEntry) AuditEntry {
	details := map[string]string(entry.Details)
	if details == nil {
		details = map[string]string{}
	}
	return AuditEntry{
		ID:      entry.ID.String(),
		At:      entry.At.UTC(),
		Actor:   Actor{Kind: entry.ActorKind, ID: optionalID(entry.ActorID), Name: entry.ActorName},
		Action:  entry.Action,
		Subject: Subject{ID: optionalID(entry.SubjectID), Name: entry.SubjectName},
		Details: details,
	}
}

func optionalID(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	text := id.String()
	return &text
}
