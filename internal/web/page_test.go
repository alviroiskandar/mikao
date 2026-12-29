package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/go-chi/chi/v5"

	"mikao/internal/netguard"
	"mikao/internal/service"
)

var testAssets = fstest.MapFS{
	".vite/manifest.json": {Data: []byte(`{
		"src/browser.tsx": {"file": "assets/browser-1.js", "css": ["assets/browser-2.css"], "imports": ["_shared.js"]},
		"_shared.js": {"file": "assets/shared-3.js", "css": ["assets/shared-4.css"], "imports": ["src/browser.tsx"]},
		"src/advanced/Columns.tsx": {"file": "assets/columns-5.js", "css": ["assets/columns-6.css"], "imports": ["_shared.js"], "isDynamicEntry": true}
	}`)},
	"assets/browser-1.js":  {Data: []byte("script")},
	"assets/browser-2.css": {Data: []byte("style")},
	"favicon.svg":          {Data: []byte("<svg/>")},
}

func testHandler(t *testing.T, rendererURL string) http.Handler {
	t.Helper()
	h, err := Handler(Options{
		Origin:      "https://mikao.example",
		RendererURL: rendererURL,
		Assets:      testAssets,
		Log:         slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(h http.Handler, path string, cookies ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for _, cookie := range cookies {
		r.Header.Add("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func contains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
}

func TestFrontPage(t *testing.T) {
	var received string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received = string(body)
		write(`{"html":"<h1>Hi</h1>","head":{"title":"<T>","description":"\"D\""}}`)(w, r)
	}))
	defer srv.Close()

	r := httptest.NewRequest(http.MethodGet, "http://evil.example/", nil)
	w := httptest.NewRecorder()
	testHandler(t, srv.URL).ServeHTTP(w, r)

	view := `{"theme":"system","user":null,"page":{"name":"front","data":{}},"account":null,"accounts":[]}`
	if received != view {
		t.Errorf("renderer received %s", received)
	}
	contains(t, w.Body.String(),
		`<div id="root"><h1>Hi</h1></div>`,
		`<script type="application/json" id="view">`+view+`</script>`,
		`<title>&lt;T&gt;</title>`,
		`<meta name="description" content="&#34;D&#34;">`,
		`<link rel="canonical" href="https://mikao.example/">`,
		`<link rel="stylesheet" href="/assets/browser-2.css">`,
		`<link rel="stylesheet" href="/assets/shared-4.css">`,
		`<script type="module" src="/assets/browser-1.js"></script>`)
	if w.Code != http.StatusOK {
		t.Errorf("status %d", w.Code)
	}
	for name, want := range map[string]string{
		"Content-Type":            "text/html; charset=utf-8",
		"Content-Security-Policy": contentSecurityPolicy(nil),
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "private, no-cache",
		"X-Robots-Tag":            "",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestDocumentWithoutRenderer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	for _, url := range []string{"", srv.URL} {
		w := get(testHandler(t, url), "/")
		if w.Code != http.StatusOK {
			t.Errorf("status %d", w.Code)
		}
		contains(t, w.Body.String(),
			`<div id="root"></div>`, `<title>mikao</title>`, `"name":"front"`,
			`<link rel="canonical" href="https://mikao.example/">`)
	}
}

func TestNotFound(t *testing.T) {
	h := testHandler(t, "")
	for _, path := range []string{"/nothing", "/a/b%2Fc", pagesAPI + "/nothing"} {
		w := get(h, path)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, w.Code)
		}
		contains(t, w.Body.String(), `"name":"not-found"`)
		if strings.Contains(w.Body.String(), "canonical") {
			t.Errorf("%s: has a canonical URL", path)
		}
		if w.Header().Get("X-Robots-Tag") != "noindex" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", path, w.Header())
		}
	}
}

func TestViewOfAPage(t *testing.T) {
	w := get(testHandler(t, ""), pagesAPI+"/", "theme=dark")
	if got, want := w.Body.String(), `{"theme":"dark","user":null,"page":{"name":"front","data":{}},"account":null,"accounts":[]}`; got != want {
		t.Errorf("got %s", got)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type %q", got)
	}
	if w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Error("may be indexed")
	}
}

func TestThemeCookie(t *testing.T) {
	h := testHandler(t, "")
	for cookie, want := range map[string]string{
		"theme=dark": "dark", "theme=light": "light", `theme="><script>`: "system", "other=dark": "system",
	} {
		contains(t, get(h, "/", cookie).Body.String(),
			`<html lang="en" data-theme="`+want+`">`, `"theme":"`+want+`"`)
	}
}

type note struct {
	Text string `json:"text"`
}

func (note) PageName() string { return "note" }

func TestTextCannotEndTheData(t *testing.T) {
	text := "</script><script>alert(1)</script><!-- <SCRIPT ]]> & \u2028 \u2029 \xff"
	w := servePage(func(*http.Request, *service.Login) (page, error) { return page{data: note{text}}, nil })
	_, rest, _ := strings.Cut(w.Body.String(), `<script type="application/json" id="view">`)
	data, _, _ := strings.Cut(rest, "</script>")
	if strings.ContainsAny(data, "<>&\u2028\u2029") {
		t.Errorf("not escaped: %s", data)
	}
	var view struct{ Page struct{ Data note } }
	if err := json.Unmarshal([]byte(data), &view); err != nil {
		t.Fatal(err)
	}
	if want := strings.ToValidUTF8(text, "\ufffd"); view.Page.Data.Text != want {
		t.Errorf("got %q, want %q", view.Page.Data.Text, want)
	}
}

func TestLoaderErrorsOfTheService(t *testing.T) {
	var log bytes.Buffer
	p := &pages{auth: &auth{}, log: slog.New(slog.NewTextHandler(&log, nil))}
	for _, test := range []struct {
		err    error
		status int
		name   string
	}{
		{fmt.Errorf("x: %w", service.ErrNotFound), http.StatusNotFound, "not-found"},
		{service.ErrNotAllowed, http.StatusNotFound, "not-found"},
		{&service.InputError{Field: "after", Problem: "does not name a page"}, http.StatusNotFound, "not-found"},
		{fmt.Errorf("query: %w", context.Canceled), http.StatusInternalServerError, "server-error"},
	} {
		r := chi.NewRouter()
		p.handlePublic(r, "/", func(*http.Request, *service.Login) (page, error) { return page{}, test.err })
		for _, path := range []string{"/", pagesAPI + "/"} {
			w := get(r, path)
			if w.Code != test.status {
				t.Errorf("%v: status %d", test.err, w.Code)
			}
			contains(t, w.Body.String(), `"name":"`+test.name+`"`)
		}
	}
	if log.Len() != 0 {
		t.Errorf("logged as failures of mikao:\n%s", &log)
	}
}

func TestLoaderErrors(t *testing.T) {
	w := servePage(func(*http.Request, *service.Login) (page, error) { return page{}, errors.New("secret detail") })
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status %d", w.Code)
	}
	contains(t, w.Body.String(), `"name":"server-error"`)
	if strings.Contains(w.Body.String(), "secret") {
		t.Error("the answer has the error's text")
	}
}

// servePage serves a page of which load is the loader.
func servePage(load publicLoader) *httptest.ResponseRecorder {
	p := &pages{auth: &auth{}, log: slog.New(slog.DiscardHandler)}
	r := chi.NewRouter()
	p.handlePublic(r, "/", load)
	return get(r, "/")
}

func TestAssets(t *testing.T) {
	h := testHandler(t, "")
	for _, test := range []struct{ path, contentType, cache string }{
		{"/assets/browser-1.js", "text/javascript", "immutable"},
		{"/assets/browser-2.css", "text/css", "immutable"},
		{"/favicon.svg", "image/svg+xml", "max-age=3600"},
	} {
		w := get(h, test.path)
		if w.Code != http.StatusOK ||
			!strings.HasPrefix(w.Header().Get("Content-Type"), test.contentType) ||
			!strings.Contains(w.Header().Get("Cache-Control"), test.cache) {
			t.Errorf("%s: status %d, headers %v", test.path, w.Code, w.Header())
		}
	}
	for _, path := range []string{"/assets/", "/assets/old.js", "/.vite/manifest.json", "/api/v1/other"} {
		w := get(h, path)
		if w.Code != http.StatusNotFound || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s: status %d, headers %v", path, w.Code, w.Header())
		}
	}
}

func TestBrokenAssets(t *testing.T) {
	for _, files := range []fstest.MapFS{
		{},
		{".vite/manifest.json": {Data: []byte("{")}},
		{".vite/manifest.json": {Data: []byte("{}")}},
	} {
		if _, err := Handler(Options{Assets: files, Log: slog.New(slog.DiscardHandler)}); err == nil {
			t.Errorf("accepted %v", files)
		}
	}
}

func TestHead(t *testing.T) {
	w := httptest.NewRecorder()
	testHandler(t, "").ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/", nil))
	if w.Code != http.StatusOK {
		t.Errorf("status %d", w.Code)
	}
}

// The policy relies on documents having no script of their own.
func TestDocumentHasNoInlineScript(t *testing.T) {
	body := get(testHandler(t, ""), "/").Body.String()
	for _, tag := range regexp.MustCompile(`<script[^>]*>`).FindAllString(body, -1) {
		if !strings.Contains(tag, " src=") && !strings.Contains(tag, `type="application/json"`) {
			t.Errorf("inline script: %s", tag)
		}
	}
}

func TestPlainMediaIsForDevelopment(t *testing.T) {
	want := "img-src 'self' https:; media-src https:;"
	if got := contentSecurityPolicy(nil); !strings.Contains(got, want) || strings.Contains(got, "http:") {
		t.Errorf("got %s", got)
	}
	guard, err := netguard.New(" Misskey.localhost:4101,localhost:80")
	if err != nil {
		t.Fatal(err)
	}
	h, err := Handler(Options{PlainMediaHosts: guard.Exempt(), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	const hosts = " http://localhost:80 http://misskey.localhost:4101;"
	want = "script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src 'self' https:" + hosts + " media-src https:" + hosts
	if got := w.Header().Get("Content-Security-Policy"); !strings.Contains(got, want) {
		t.Errorf("got %s", got)
	}
}
