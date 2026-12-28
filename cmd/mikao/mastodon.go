//go:build mastodon

package main

import "mikao/internal/service"

// Only a program that was built for tests, with the tag "mastodon", connects
// accounts on Mastodon servers. mikao cannot read with them yet, so no
// setting of a normal one allows it.
func init() { moreOptions = append(moreOptions, service.WithMastodon()) }
