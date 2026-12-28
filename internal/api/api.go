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
	"strings"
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

// Setting is a system setting.
type Setting struct {
	Name string              `json:"name"`
	Kind service.SettingKind `json:"kind"`
	// Value is a boolean for the kind "switch". For "servers" it is a
	// list of URLs, which is empty if any server is meant.
	Value       any    `json:"value"`
	Default     any    `json:"default"`
	Description string `json:"description"`
}

// NewSetting presents a setting.
func NewSetting(setting service.Setting) Setting {
	return Setting{
		Name:        setting.Name,
		Kind:        setting.Kind,
		Value:       settingValue(setting.Kind, setting.Value),
		Default:     settingValue(setting.Kind, setting.Default),
		Description: setting.Description,
	}
}

// Settings is all settings.
type Settings struct {
	Items []Setting `json:"items"`
}

// NewSettings presents settings.
func NewSettings(settings []service.Setting) Settings {
	result := Settings{Items: make([]Setting, 0, len(settings))}
	for _, setting := range settings {
		result.Items = append(result.Items, NewSetting(setting))
	}
	return result
}

// SettingChange is a setting after a change.
type SettingChange struct {
	Setting
	// Previous is null if the value before could not be read.
	Previous any `json:"previous"`
}

// NewSettingChange presents a change of a setting.
func NewSettingChange(change service.SettingChange) SettingChange {
	result := SettingChange{Setting: NewSetting(change.Setting)}
	if change.Previous != "" {
		result.Previous = settingValue(change.Kind, change.Previous)
	}
	return result
}

func settingValue(kind service.SettingKind, text string) any {
	switch {
	case kind == service.SettingSwitch:
		return text == "true"
	case text == service.AnyServer:
		return []string{}
	}
	return strings.Fields(text)
}

func optionalID(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	text := id.String()
	return &text
}
