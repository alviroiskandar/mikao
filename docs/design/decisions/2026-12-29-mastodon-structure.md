# 2026-12-29: Mastodon answers in mikao's own types

A connected account is used through an interface, which has what an
account's server can do. Misskey's client is one implementation, and the one
for Mastodon turns posts, users and notifications into the types that mikao
has now. These come from Misskey, and get new fields for what only Mastodon
has. Fields are not renamed, as `--json` promises, and a page or an operation
is written once.

- The place for the interface is there: `activeAccount` in `internal/service`
  is the only way to a server. In a trial, mikao compiled with an interface in
  that place after one changed line.
- The path of Misskey accounts stays as it is, and so do its tests. That is
  what is in use.
- Service and pages ask what a server can do, never what it is. Only the
  client knows that.

The price is that words such as "renote" stay in the code and in JSON, also
for Mastodon, while pages show the words of the account's server.

Rejected:

- A new model that belongs to neither, into which both are translated. It is
  the cleanest, but every path of Misskey would be rewritten for it.
- Pages, operations and a part of the service for Mastodon alone. Nothing
  could break for Misskey, but it is about half as much work again, and every
  later feature would be built twice.
- Mastodon's HTML turned into Misskey's markup, so that one text is enough.
  What strangers have typed as plain text would become markup. The HTML
  is read into a small tree of known elements instead, which React renders;
  mikao never inserts it into a page.
