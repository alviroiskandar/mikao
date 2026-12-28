# 5. Misskey access

## Calls

- Keys travel in the `Authorization` header, never in a URL. That holds
  for the WebSocket too.
- Reads may be retried. Writes are not retried when their outcome is
  unknown: `notes/create` has no idempotency key, so a retry after a
  timeout could post twice. The user is told that the result is unknown.
- Misskey counts most limits per account and endpoint, across all of an
  account's clients. A refused call counts as well. After a 429 mikao
  waits for `Retry-After` and shows the user when the action is possible
  again.
- Notifications are read with `markAsRead` false. They are marked as
  read only when the user has seen them.

## Caching

Redis caches answers briefly to absorb repeated page loads.

- Server details and emoji lists are fetched without a key and cached
  per server.
- Everything else depends on who asks and is cached per connection,
  never shared between connections, even on the same server.

## Streaming

`mikao serve` keeps one WebSocket to Misskey for each connection that
some browser tab is watching, and passes its events to all of those
tabs. It closes the socket shortly after the last tab goes. When it
reconnects after a failure it waits increasingly long, and tells the
tabs to fetch what they missed.

Misskey answers 401 to a WebSocket whose key is wrong or lacks
`read:account`. It does not always end an open one when its key is
revoked: 2026.12.1 closes it with code 1008, 2026.9.0 keeps sending. So
mikao closes the socket itself when a connection is disabled or removed.

Browsers receive events over a WebSocket rather than server-sent
events: over HTTP/1.1 a browser opens at most six connections to a
site, which several tabs of several accounts would exhaust.
