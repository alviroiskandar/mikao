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

// assets serves the files built by Vite and knows their hashed names.
type assets struct {
	files  fs.FS
	paths  []string
	Script string
	Styles []string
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

	// The script loads the chunks it imports, but not their styles.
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
		for _, file := range manifest[name].CSS {
			if !slices.Contains(a.Styles, "/"+file) {
				a.Styles = append(a.Styles, "/"+file)
			}
		}
	}
	visit(entry)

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
