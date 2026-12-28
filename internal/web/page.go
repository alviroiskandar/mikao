package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"

	"mikao/internal/web/pagedata"
)

// page is what a loader found for a request.
type page struct {
	data pagedata.Data
	// canonical is the path search engines list the page under. Without
	// it the page is private: not indexed and never stored.
	canonical string
}

// loader gets a page's data. It returns errNotFound for what does not
// exist or is not the reader's to see; any other error answers 500.
type loader func(*http.Request) (page, error)

var errNotFound = errors.New("not found")

// pagesAPI is the prefix under which each page's view is found as JSON.
const pagesAPI = "/api/v1/pages"

// pages answers with documents and views.
type pages struct {
	origin   string
	assets   assets
	renderer *renderer // nil if there is none
	log      *slog.Logger
}

// handle serves a page as a document, for loading it, and as JSON, for
// navigating to it.
func (p *pages) handle(r chi.Router, pattern string, load loader) {
	r.Get(pattern, func(w http.ResponseWriter, r *http.Request) { p.document(w, r, load) })
	r.Get(pagesAPI+pattern, func(w http.ResponseWriter, r *http.Request) { p.view(w, r, load) })
}

// load returns the page to show, whatever happens, and its status.
func (p *pages) load(r *http.Request, load loader) (page, int) {
	found, err := load(r)
	switch {
	case errors.Is(err, errNotFound):
		return page{data: pagedata.NotFound{}}, http.StatusNotFound
	case err != nil:
		p.log.Error("page not loaded", "path", r.URL.Path, "error", err)
		return page{data: pagedata.ServerError{}}, http.StatusInternalServerError
	}
	return found, http.StatusOK
}

func (p *pages) view(w http.ResponseWriter, r *http.Request, load loader) {
	found, status := p.load(r, load)
	view, err := json.Marshal(pagedata.NewView(theme(r), found.data))
	if err != nil {
		p.fail(w, r, err)
		return
	}
	private(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(view)
}

func (p *pages) document(w http.ResponseWriter, r *http.Request, load loader) {
	found, status := p.load(r, load)
	view := pagedata.NewView(theme(r), found.data)
	// Marshal escapes <, >, & and U+2028 and U+2029, so that no text in
	// the data can end the script element that holds it.
	encoded, err := json.Marshal(view)
	if err != nil {
		p.fail(w, r, err)
		return
	}

	// The same bytes go to the renderer and to the browser, so both
	// render from the same data.
	out := rendered{Head: head{Title: "mikao"}}
	if p.renderer != nil {
		if answer, ok := p.renderer.render(r.Context(), view.Page.Name, encoded); ok {
			out = answer
		}
	}
	canonical := ""
	if found.canonical != "" && p.origin != "" {
		canonical = p.origin + found.canonical
	}

	var body bytes.Buffer
	err = documentTemplate.Execute(&body, map[string]any{
		"Theme":     view.Theme,
		"Head":      out.Head,
		"Canonical": canonical,
		"Assets":    p.assets,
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
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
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
{{- range .Assets.Styles}}
<link rel="stylesheet" href="{{.}}">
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
