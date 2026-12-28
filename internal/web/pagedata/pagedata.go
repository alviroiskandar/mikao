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

// Pages lists every page's data.
var Pages = []Data{
	Front{},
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

// NotFound is shown for a URL that leads to nothing the reader may see.
type NotFound struct{}

// ServerError is shown if loading the page's data failed.
type ServerError struct{}

// PageName implements Data.
func (Front) PageName() string { return "front" }

// PageName implements Data.
func (NotFound) PageName() string { return "not-found" }

// PageName implements Data.
func (ServerError) PageName() string { return "server-error" }

// View is everything React needs to show a page. The document embeds it,
// the renderer receives it, and later navigation fetches it.
type View struct {
	Theme Theme `json:"theme"`
	Page  Page  `json:"page"`
}

// Page is a page's data under its name.
type Page struct {
	Name string `json:"name"`
	Data Data   `json:"data"`
}

// NewView returns the view showing data.
func NewView(theme Theme, data Data) View {
	return View{Theme: theme, Page: Page{Name: data.PageName(), Data: data}}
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
