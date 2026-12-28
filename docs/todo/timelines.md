# timelines

Add the home, local, social and global timelines and the thread page,
with `mikao timeline` and `mikao note show`.

## Why

The home page is the centre of the client.

## Scope

- Paging in both directions, service, API, pages and commands.

## Design notes

- Servers can turn off the local and global timelines.
- Converting Misskey's notes to `internal/web/pagedata/note.go` fills in
  the URLs of the server's own emoji from its list, sorts the reactions
  and leaves no slice or map nil. A remote note without `url` has `uri`.
- The policy blocks media over plain HTTP, so those of the local
  instances do not show. Allowing the hosts in `MIKAO_DEV_MISSKEY_HOSTS`
  would change that.

## Depends on

- `web-connections`
- `cache`

## Done when

- Browser test on a local instance.
