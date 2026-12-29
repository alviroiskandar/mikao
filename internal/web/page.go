package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"mikao/internal/misskey"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// page is what a loader found for a request.
type page struct {
	data pagedata.Data
	// canonical is the path search engines list the page under. Without
	// it the page is private: not indexed and never stored.
	canonical string
	// connection is the account whose page it is, if it is one's.
	connection *service.Connection
}

// loader gets a page's data for a user who is logged in. It returns
// errNotFound for what does not exist or is not the reader's to see. The
// service's errors for that, for what is not allowed and for input, here
// from the URL, have the same answer. For a page of an account, an error
// of its server says what is wrong there. Any other error answers 500.
type loader func(*http.Request, service.Login) (page, error)

// publicLoader is a loader for everybody. login is nil if nobody is
// logged in.
type publicLoader func(r *http.Request, login *service.Login) (page, error)

// redirectError is what a loader returns to show another page instead.
type redirectError struct{ to string }

func (e *redirectError) Error() string { return "shown elsewhere: " + e.to }

// pagesAPI is the prefix under which each page's view is found as JSON.
const pagesAPI = "/api/v1/pages"

// pages answers with documents and views.
type pages struct {
	auth     *auth
	origin   string
	assets   assets
	renderer *renderer // nil if there is none
	log      *slog.Logger
}

// handle serves a page to users who are logged in. Others are sent to
// the login, which leads back to it.
func (p *pages) handle(r chi.Router, pattern string, load loader) {
	p.handlePublic(r, pattern, func(r *http.Request, login *service.Login) (page, error) {
		if login == nil {
			return page{}, errNotLoggedIn
		}
		return load(r, *login)
	})
}

// handlePublic serves a page to everybody. Every page is served as a
// document, for loading it, and as JSON, for navigating to it.
func (p *pages) handlePublic(r chi.Router, pattern string, load publicLoader) {
	r.Get(pattern, func(w http.ResponseWriter, r *http.Request) { p.document(w, r, load) })
	r.Get(pagesAPI+pattern, func(w http.ResponseWriter, r *http.Request) { p.view(w, r, load) })
}

// shown is the page that answers a request.
type shown struct {
	view      pagedata.View
	status    int
	canonical string // of page
	// retryAfter is how long to wait after the status 429.
	retryAfter time.Duration
}

// load returns the page to show. Its only errors are errNotLoggedIn and
// a redirectError; for others there is a page.
func (p *pages) load(r *http.Request, load publicLoader) (shown, error) {
	var user *pagedata.Reader
	var found page
	login, err := p.auth.login(r)
	if err == nil {
		if login != nil {
			user = &pagedata.Reader{Name: login.User.Name, Administration: adminSectionsFor(login.User)}
		}
		found, err = load(r, login)
	}
	account := found.connection // Also of its pages that do not exist.
	accounts := []pagedata.Account{}
	if login != nil {
		list, listErr := accountsOf(r, p.auth.service, *login)
		if listErr == nil {
			accounts = list
		} else if err == nil {
			err = listErr
		}
	}
	status := http.StatusOK
	var wait time.Duration
	var elsewhere *redirectError
	var input *service.InputError
	switch {
	case errors.Is(err, errNotLoggedIn) || errors.As(err, &elsewhere):
		return shown{}, err
	case errors.Is(err, errNotFound) || errors.Is(err, service.ErrNotFound) ||
		errors.Is(err, service.ErrNotAllowed) || errors.As(err, &input):
		found, status = page{data: pagedata.NotFound{}}, http.StatusNotFound
	case account != nil && !errors.Is(err, context.Canceled) &&
		(isOfServer(err) || errors.Is(err, service.ErrTimelineOff) ||
			errors.Is(err, service.ErrNoTimeline) || errors.Is(err, service.ErrNotSupported) ||
			errors.Is(err, service.ErrNoteHidden) || errors.Is(err, service.ErrNotToPassOn) ||
			errors.Is(err, service.ErrNotToQuote)):
		logRemote(r, p.log, err)
		var data pagedata.ServerProblem
		data, status = serverProblem(err)
		found = page{data: data}
		if status == http.StatusTooManyRequests {
			wait = retryAfter(err)
		}
	case err != nil:
		// The script gives up a page when the reader goes on to another.
		if !errors.Is(err, context.Canceled) {
			p.log.Error("page not loaded", "path", r.URL.Path, "error", err)
		}
		found, status = page{data: pagedata.ServerError{}}, http.StatusInternalServerError
	}
	view := pagedata.NewView(theme(r), user, found.data)
	view.Advanced = isAdvanced(r)
	if account != nil {
		current := newAccount(*account)
		for _, other := range accounts {
			if other.ID == current.ID {
				current.ScheduledProblems = other.ScheduledProblems
			}
		}
		view.Account = &current
	}
	view.Accounts = accounts
	return shown{view, status, found.canonical, wait}, nil
}

func (s shown) setRetryAfter(w http.ResponseWriter) {
	if s.retryAfter > 0 {
		setRetryAfter(w, s.retryAfter)
	}
}

// serverProblem returns what to show for a server problem, and the status.
func serverProblem(err error) (pagedata.ServerProblem, int) {
	status, detail, _ := describe(err)
	data := pagedata.ServerProblem{Code: detail.Code, Message: detail.Message}
	var remote *misskey.Error
	if status == http.StatusTooManyRequests && errors.As(err, &remote) && remote.RetryAfter > 0 {
		// The page shows the time by itself, and keeps it current.
		_, detail, _ = describe(misskey.ErrRateLimited)
		at := time.Now().Add(remote.RetryAfter).UTC()
		data.Message, data.RetryAt = detail.Message, &at
	}
	if status == http.StatusConflict {
		// For a page, the script takes this status for a redirect.
		status = http.StatusForbidden
	}
	return data, status
}

func (p *pages) view(w http.ResponseWriter, r *http.Request, load publicLoader) {
	found, err := p.load(r, load)
	if err != nil {
		// The browser then loads the document, and is redirected.
		writeError(w, r, p.log, err)
		return
	}
	view, err := json.Marshal(found.view)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	private(w)
	found.setRetryAfter(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(found.status)
	_, _ = w.Write(view)
}

func (p *pages) document(w http.ResponseWriter, r *http.Request, load publicLoader) {
	found, err := p.load(r, load)
	if err != nil {
		to := loginURL(r)
		var elsewhere *redirectError
		if errors.As(err, &elsewhere) {
			to = elsewhere.to
		}
		private(w)
		http.Redirect(w, r, to, http.StatusSeeOther)
		return
	}
	// Marshal escapes <, >, & and U+2028 and U+2029, so that no text in
	// the data can end the script element that holds it.
	encoded, err := json.Marshal(found.view)
	if err != nil {
		p.fail(w, r, err)
		return
	}

	// The same bytes go to the renderer and to the browser, so both
	// render from the same data.
	out := rendered{Head: head{Title: "mikao"}}
	if p.renderer != nil {
		if answer, ok := p.renderer.render(r.Context(), found.view.Page.Name, encoded); ok {
			out = answer
		}
	}
	canonical := ""
	if found.canonical != "" && p.origin != "" {
		canonical = p.origin + found.canonical
	}

	var body bytes.Buffer
	err = documentTemplate.Execute(&body, map[string]any{
		"Theme":     found.view.Theme,
		"Head":      out.Head,
		"Canonical": canonical,
		"Assets":    p.assets,
		"Styles":    p.assets.stylesOf(found.view.Page.Name),
		"Preloads":  p.assets.preloadsOf(found.view.Page.Name),
		"HTML":      template.HTML(out.HTML), //nolint:gosec // React escaped it.
		"View":      template.JS(encoded),    //nolint:gosec // Marshal escaped it.
	})
	if err != nil {
		p.fail(w, r, err)
		return
	}
	if found.canonical == "" {
		private(w)
	} else {
		// It depends on cookies, so only the reader's browser may keep it.
		w.Header().Set("Cache-Control", "private, no-cache")
	}
	found.setRetryAfter(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(found.status)
	_, _ = w.Write(body.Bytes())
}

// fail answers a request for which not even an error page can be made.
func (p *pages) fail(w http.ResponseWriter, r *http.Request, err error) {
	p.log.Error("page not written", "path", r.URL.Path, "error", err)
	private(w)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}

// private keeps an answer out of search engines and caches.
func private(w http.ResponseWriter) {
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Cache-Control", "no-store")
}

// theme returns the theme chosen in web/src/ThemePicker.tsx.
func theme(r *http.Request) pagedata.Theme {
	cookie, err := r.Cookie("theme")
	if err != nil || !slices.Contains(pagedata.ThemeSystem.Values(), cookie.Value) {
		return pagedata.ThemeSystem
	}
	return pagedata.Theme(cookie.Value)
}

// isAdvanced reports whether this browser shows advanced mode, which is chosen
// in web/src/frame/ModePicker.tsx. A phone and a large screen of the same user
// can differ.
func isAdvanced(r *http.Request) bool {
	cookie, err := r.Cookie("mode")
	return err == nil && cookie.Value == "advanced"
}

// documentTemplate is every page's document. An empty root element tells
// web/src/browser.tsx to render the page itself, so nothing else, not
// even a space, may be in it.
var documentTemplate = template.Must(template.New("document").Parse(`<!DOCTYPE html>
<html lang="en" data-theme="{{.Theme}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Head.Title}}</title>
{{- with .Head.Description}}
<meta name="description" content="{{.}}">
{{- end}}
{{- with .Canonical}}
<link rel="canonical" href="{{.}}">
{{- end}}
{{- if .Assets.Script}}
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
{{- range .Styles}}
<link rel="stylesheet" href="{{.}}">
{{- end}}
{{- range .Preloads}}
<link rel="modulepreload" href="{{.}}">
{{- end}}
<script type="module" src="{{.Assets.Script}}"></script>
{{- end}}
</head>
<body>
<div id="root">{{.HTML}}</div>
<script type="application/json" id="view">{{.View}}</script>
</body>
</html>
`))
