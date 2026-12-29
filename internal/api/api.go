// Package api defines how mikao presents its data to programs: what
// "mikao --json" prints and the JSON API returns. For the first, the names
// of the fields are a promise to scripts, so a change may add some but not
// rename or remove any. The JSON API itself is private and promises nothing;
// docs/api describes it.
//
// Everything here may be shown to whoever may run the operation behind
// it. Times are in UTC, ids are strings, and lists and maps are never
// null.
package api

import (
	"encoding/json"
	"strings"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/misskey"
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
	// TOTP is whether a login needs a second step.
	TOTP bool `json:"totp"`
}

// NewUser presents a user.
func NewUser(user service.User) User {
	return User{
		ID:        user.ID.String(),
		Name:      user.Name,
		Role:      user.Role,
		Disabled:  user.Disabled,
		CreatedAt: user.CreatedAt.UTC(),
		TOTP:      user.TOTP,
	}
}

// Connection joins a user to an account on a Misskey server.
type Connection struct {
	ID    string `json:"id"`
	Owner Owner  `json:"owner"`
	// Software is what the server runs.
	Software service.Software `json:"software"`
	// Account is <username>@<host>, which names the connection among
	// those of its owner.
	Account  string `json:"account"`
	Server   string `json:"server"` // URL
	Host     string `json:"host"`
	UserID   string `json:"userId"` // on the server
	Username string `json:"username"`
	// DisplayName and AvatarURL are empty if the account has none.
	DisplayName string                  `json:"displayName"`
	AvatarURL   string                  `json:"avatarUrl"`
	State       service.ConnectionState `json:"state"`
	// DisabledBy is null unless the state is "disabled".
	DisabledBy  *service.Party `json:"disabledBy"`
	Permissions Permissions    `json:"permissions"`
	CreatedAt   time.Time      `json:"createdAt"`
	// CheckedAt is when the server last described the account and the
	// permissions.
	CheckedAt time.Time `json:"checkedAt"`
}

// Owner is the user a connection belongs to.
type Owner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Permissions are those that mikao uses. Unknown are the ones the server
// did not tell about.
type Permissions struct {
	Granted []misskey.Permission `json:"granted"`
	Missing []misskey.Permission `json:"missing"`
	Unknown []misskey.Permission `json:"unknown"`
}

// NewConnection presents a connection.
func NewConnection(c service.Connection) Connection {
	result := Connection{
		ID:          c.ID.String(),
		Owner:       Owner{ID: c.OwnerID.String(), Name: c.OwnerName},
		Software:    c.Software,
		Account:     c.Address(),
		Server:      c.Origin,
		Host:        c.Host,
		UserID:      c.RemoteID,
		Username:    c.Username,
		DisplayName: c.DisplayName,
		AvatarURL:   c.AvatarURL,
		State:       c.State,
		Permissions: Permissions{
			Granted: notNull(c.Permissions.Granted),
			Missing: notNull(c.Permissions.Missing),
			Unknown: notNull(c.Permissions.Unknown),
		},
		CreatedAt: c.CreatedAt.UTC(),
		CheckedAt: c.CheckedAt.UTC(),
	}
	if c.DisabledBy != "" {
		result.DisabledBy = &c.DisabledBy
	}
	return result
}

// ReplacedKey is a connection that has got another key.
type ReplacedKey struct {
	Connection
	// OldKeyRevoked is false if the key it had may still be valid, though no
	// connection has it.
	OldKeyRevoked bool `json:"oldKeyRevoked"`
}

// NewReplacedKey presents the result of replacing a key.
func NewReplacedKey(result service.Revocation) ReplacedKey {
	return ReplacedKey{NewConnection(result.Connection), result.Err == nil}
}

// RemovedConnection is a connection that is gone.
type RemovedConnection struct {
	Connection
	// KeyRevoked is false if its key may still be valid, though no other
	// connection has it.
	KeyRevoked bool `json:"keyRevoked"`
}

// NewRemovedConnection presents the result of removing a connection.
func NewRemovedConnection(result service.Revocation) RemovedConnection {
	return RemovedConnection{NewConnection(result.Connection), result.Err == nil}
}

func notNull[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// EncryptionKey is a key that encrypts what is stored, by its id.
type EncryptionKey struct {
	ID string `json:"id"`
	// Current is the key for new values.
	Current bool `json:"current"`
	// InFile is false for a key that the key file lacks.
	InFile bool `json:"inFile"`
	// Connections counts those whose access token is encrypted with it,
	// and Usable those of them that the server has not refused.
	Connections int64 `json:"connections"`
	Usable      int64 `json:"usable"`
	// TOTPUsers counts the users whose second login step needs it.
	TOTPUsers int64 `json:"totpUsers"`
	// Apps counts the applications at Mastodon servers whose secret needs it.
	Apps int64 `json:"applications"`
}

// NewEncryptionKey presents a key.
func NewEncryptionKey(key service.EncryptionKey) EncryptionKey { return EncryptionKey(key) }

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

// Setting is a system setting.
type Setting struct {
	Name string              `json:"name"`
	Kind service.SettingKind `json:"kind"`
	// Value is a boolean for the kind "switch" and a number for "number".
	// For "servers" it is a list of URLs, which is empty if any server is
	// meant.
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
	case kind == service.SettingNumber:
		return json.Number(text)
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
