// Package misskey calls the HTTP API of a Misskey server, and reads its
// stream of events.
//
// Failures are *Error and of one of the kinds listed there. Reads are
// repeated once if the connection or a gateway failed. Writes are never
// repeated: when a write may have reached Misskey and its answer does
// not tell what became of it, the error is ErrOutcomeUnknown.
//
// The types can be decoded from JSON by themselves, since the streaming
// API sends the same objects. They hold what mikao uses. Fields,
// notification types and other values that mikao does not know are no
// error.
package misskey
