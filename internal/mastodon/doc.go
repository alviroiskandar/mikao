// Package mastodon calls the HTTP API of a Mastodon server: what it takes
// to connect an account, to read timelines, threads, users and notifications,
// to follow users, and to post.
//
// Failures are *Error and of one of the kinds listed there, which follow
// from the status and the headers of an answer. The text of an error is of
// no use for that, as Mastodon translates it into the user's language.
// Reads are repeated once if the connection or a gateway failed. What
// changes something is never repeated: if its answer does not tell what
// became of it, the error is ErrOutcomeUnknown.
//
// The types hold what mikao uses. Fields and values that mikao does not
// know are no error. All texts and URLs in them are written by strangers;
// fields named HTML have markup that must not be inserted into a page.
package mastodon
