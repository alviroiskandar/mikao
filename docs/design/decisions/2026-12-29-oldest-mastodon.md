# 2026-12-29: Mastodon 4.7.0 is the oldest supported release

Mastodon supports 4.5 and 4.6 only until 2027-02-20, so support for them in
mikao would end about when it is finished. 4.7 has no date for its end yet.

A server tells the number of its API: 11 for 4.7, 12 for 5.0. mikao goes by
that and not by the version, which forks and administrators change.

Rejected:

- 4.5 and 4.6. Two more releases to test, for a short time. 4.5 also makes
  several posts if one request with an `Idempotency-Key` arrives several
  times at once, as a proxy may cause it.
- The newest 4.7 in place of 4.7.0 in the tests. It has fixes but the same
  number, and mikao does not enforce what administrators should install.

The oldest supported release moves when Mastodon ends its support.
`deploy/mastodon/compose.yaml`, the number in `internal/mastodon` and this
decision change with it.
