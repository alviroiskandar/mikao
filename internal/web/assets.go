package web

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"slices"
	"strings"
)

// entry is the browser's entry point in Vite's manifest.
const entry = "src/browser.tsx"

// lazyPages has the entry points of the pages that the script loads when they
// are shown. The document needs their styles from the start.
var lazyPages = map[string]string{"columns": "src/advanced/Columns.tsx"}

// assets serves the files built by Vite and knows their hashed names.
type assets struct {
	files  fs.FS
	paths  []string
	Script string
	Styles []string
	// scripts has the files that Script loads. The document names them, too, or
	// the browser would learn of them only from Script.
	scripts []string
	// lazy has what the lazyPages need besides, by the names of the pages.
	lazy map[string]lazyAssets
}

type lazyAssets struct{ scripts, styles []string }

// stylesOf returns the styles for the document of a page.
func (a assets) stylesOf(page string) []string {
	return slices.Concat(a.Styles, a.lazy[page].styles)
}

// preloadsOf returns the scripts that a page needs besides Script.
func (a assets) preloadsOf(page string) []string {
	return slices.Concat(a.scripts, a.lazy[page].scripts)
}

// loadAssets reads the build in files. Without one (nil), pages have
// neither script nor style.
func loadAssets(files fs.FS) (assets, error) {
	a := assets{files: files}
	if files == nil {
		return a, nil
	}
	data, err := fs.ReadFile(files, ".vite/manifest.json")
	if err != nil {
		return a, fmt.Errorf("asset manifest: %w", err)
	}
	var manifest map[string]struct {
		File    string   `json:"file"`
		CSS     []string `json:"css"`
		Imports []string `json:"imports"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return a, fmt.Errorf("asset manifest: %w", err)
	}
	if manifest[entry].File == "" {
		return a, fmt.Errorf("asset manifest: no %s", entry)
	}
	a.Script = "/" + manifest[entry].File

	// The script loads the chunks it imports, but not their styles. Each file
	// is returned once, and none of those that known has.
	filesFrom := func(entry string, known lazyAssets) (found lazyAssets) {
		add := func(to *[]string, file string, known []string) {
			if path := "/" + file; !slices.Contains(known, path) && !slices.Contains(*to, path) {
				*to = append(*to, path)
			}
		}
		var visited []string
		var visit func(name string)
		visit = func(name string) {
			if slices.Contains(visited, name) {
				return
			}
			visited = append(visited, name)
			for _, dependency := range manifest[name].Imports {
				visit(dependency)
			}
			add(&found.scripts, manifest[name].File, known.scripts)
			for _, file := range manifest[name].CSS {
				add(&found.styles, file, known.styles)
			}
		}
		visit(entry)
		return found
	}
	own := filesFrom(entry, lazyAssets{scripts: []string{a.Script}})
	a.scripts, a.Styles = own.scripts, own.styles
	own.scripts = append(slices.Clone(own.scripts), a.Script)
	a.lazy = map[string]lazyAssets{}
	for page, from := range lazyPages {
		if manifest[from].File == "" {
			return a, fmt.Errorf("asset manifest: no %s", from)
		}
		a.lazy[page] = filesFrom(from, own)
	}

	err = fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasPrefix(path, ".") {
			a.paths = append(a.paths, "/"+path)
		}
		return err
	})
	return a, err
}

// serve answers for a.paths, the only URLs it is routed for.
func (a assets) serve(w http.ResponseWriter, r *http.Request) {
	// The names under /assets/ contain a hash of the content.
	cache := "public, max-age=3600"
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	http.ServeFileFS(w, r, a.files, strings.TrimPrefix(r.URL.Path, "/")) //nolint:gosec // One of a.paths, and fs.FS has no "..".
}
