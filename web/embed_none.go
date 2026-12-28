//go:build !webassets

// Package web holds the browser's files; see embed.go.
package web

import "io/fs"

// Assets returns nil: this build has no files for the browser.
func Assets() fs.FS { return nil }
