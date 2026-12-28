//go:build webassets

// Package web holds the browser's files as built by Vite. They are part
// of the binary only with the build tag webassets, so that Go code can
// be built, tested and linted without running a frontend build.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Assets returns the built files, or nil if there are none.
func Assets() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // Only for an invalid name.
	}
	return files
}
