// Package pagedata defines what Go tells the React application about a
// page. It is the only definition: "make web-types" writes the matching
// TypeScript to web/src/pagedata.gen.ts, and a test fails while that
// file is out of date.
//
// To add a page, define its data here and list it in Pages.
// docs/design/06-web.md describes the remaining steps.
//
// The data reaches the browser: it holds what the reader may see and
// nothing else. A slice or map must not be nil, since it would arrive as
// null.
package pagedata

import (
	"time"

	"mikao/internal/service"
)

// Pages lists every page's data.
var Pages = []Data{
	Front{},
	Start{},
	Login{},
	AccountSettings{},
	SystemSettings{},
	NotFound{},
	ServerError{},
}

// Parts lists types that components use but no page's data contains yet.
var Parts = []any{Note{}}

// Data is what one kind of page shows.
type Data interface {
	// PageName is the name React finds the page's component by.
	PageName() string
}

// Front is the public front page.
type Front struct{}

// Start is the front page for a user who is logged in.
type Start struct{}

// Login is the login page.
type Login struct {
	// Next is the path to go to afterwards, always one within mikao.
	Next string `json:"next"`
}

// AccountSettings is the page on one's own mikao user.
type AccountSettings struct {
	Name string `json:"name"`
	// Sessions has the last used first.
	Sessions []Session `json:"sessions"`
}

// Session is one of the reader's sessions.
type Session struct {
	ID string `json:"id"`
	// Current is whether this page was asked for with it.
	Current    bool      `json:"current"`
	Address    string    `json:"address"`
	UserAgent  string    `json:"userAgent"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// SystemSettings is the page on the settings of the installation.
type SystemSettings struct {
	Settings []Setting `json:"settings"`
}

// Setting is one of them, as internal/service defines it.
type Setting struct {
	Name        string      `json:"name"`
	Kind        SettingKind `json:"kind"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Value       string      `json:"value"`
}

// SettingKind says which input a setting needs.
type SettingKind string

// Values implements enum.
func (SettingKind) Values() []string {
	return []string{string(service.SettingSwitch), string(service.SettingServers)}
}

// NotFound is shown for a URL that leads to nothing the reader may see.
type NotFound struct{}

// ServerError is shown if loading the page's data failed.
type ServerError struct{}

// PageName implements Data.
func (Front) PageName() string { return "front" }

// PageName implements Data.
func (Start) PageName() string { return "start" }

// PageName implements Data.
func (Login) PageName() string { return "login" }

// PageName implements Data.
func (AccountSettings) PageName() string { return "account-settings" }

// PageName implements Data.
func (SystemSettings) PageName() string { return "system-settings" }

// PageName implements Data.
func (NotFound) PageName() string { return "not-found" }

// PageName implements Data.
func (ServerError) PageName() string { return "server-error" }

// View is everything React needs to show a page. The document embeds it,
// the renderer receives it, and later navigation fetches it.
type View struct {
	Theme Theme `json:"theme"`
	// User is who is logged in, or nil. The header shows it.
	User *User `json:"user"`
	Page Page  `json:"page"`
}

// User is what every page knows about its reader.
type User struct {
	Name string `json:"name"`
}

// Page is a page's data under its name.
type Page struct {
	Name string `json:"name"`
	Data Data   `json:"data"`
}

// NewView returns the view showing data.
func NewView(theme Theme, user *User, data Data) View {
	return View{Theme: theme, User: user, Page: Page{Name: data.PageName(), Data: data}}
}

// Theme is the reader's choice of colours.
type Theme string

// The themes. ThemeSystem follows the browser's setting.
const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

// Values implements enum.
func (Theme) Values() []string {
	return []string{string(ThemeSystem), string(ThemeLight), string(ThemeDark)}
}
