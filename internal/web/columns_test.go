package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"mikao/internal/service"
)

func TestColumns(t *testing.T) {
	t.Parallel()
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	const path = "/api/v1/me/columns"
	checkError(t, "nobody", s.browser().send("GET", path, ""), http.StatusUnauthorized, "not_logged_in")
	b := s.browser()
	b.login()
	read := func() (layout service.ColumnLayout) {
		t.Helper()
		if w := b.send("GET", path, ""); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &layout) != nil {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
		return layout
	}
	if got := b.send("GET", path, "").Body.String(); got != `{"version":0,"places":[],"quiet":[]}`+"\n" && got != `{"version":0,"places":[],"quiet":[]}` {
		t.Errorf("got %s", got)
	}
	body := `{"version":0,"places":[{"width":340,"columns":[{"id":"a","connection":"` + c.ID.String() + `","kind":"home","user":"","share":1}]}],"quiet":[]}`
	if w := b.send("PUT", path, body); w.Code != http.StatusOK {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if got := read(); got.Version != 1 || len(got.Places) != 1 || got.Places[0].Columns[0].Connection != c.ID.String() {
		t.Errorf("got %+v", got)
	}
	checkError(t, "an old version", b.send("PUT", path, body), http.StatusConflict, "columns_changed")
	checkError(t, "a wrong width", b.send("PUT", path, `{"version":1,"places":[{"width":1,"columns":[]}]}`), http.StatusUnprocessableEntity, "invalid")
	if got := read(); got.Version != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestColumnsPage(t *testing.T) {
	t.Parallel()
	s := newConnectedSite(t)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser()
	b.login()
	s.server.Calls()
	document := b.send("GET", "/columns", "").Body.String()
	contains(t, document, `"name":"columns"`, `"layout":{"version":0`, c.Address(),
		`<link rel="stylesheet" href="/assets/columns-6.css">`,
		`<link rel="modulepreload" href="/assets/shared-3.js">`, `<link rel="modulepreload" href="/assets/columns-5.js">`)
	if calls := s.server.Calls(); len(calls) != 0 {
		t.Errorf("the page has asked the server: %v", calls)
	}

	start := b.send("GET", "/", "").Body.String()
	contains(t, start, `"name":"start"`, `<link rel="modulepreload" href="/assets/shared-3.js">`)
	if strings.Contains(start, "columns-") || strings.Contains(start, "advanced") {
		t.Errorf("simple mode has something of advanced mode:\n%s", start)
	}
	if w := s.browser().send("GET", "/columns", ""); w.Code != http.StatusSeeOther {
		t.Errorf("nobody: got %d", w.Code)
	}
}
