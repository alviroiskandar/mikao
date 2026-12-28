// Package migrations holds the database schema as a series of steps.
package migrations

import "embed"

// FS contains the migrations. "mikao migrate" applies them in the order
// of the numbers their names start with.
//
//go:embed *.sql
var FS embed.FS
