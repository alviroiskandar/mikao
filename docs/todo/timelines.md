# timelines

Add the home, local, social and global timelines and the thread page,
with `mikao timeline` and `mikao note show`.

## Why

The home page is the centre of the client.

## Scope

- Paging in both directions, service, API, pages and commands.

## Design notes

- The timelines replace the page `account-home` of
  `internal/web/accounts.go`. Register theirs in the same way, with `page`
  of `accounts`.
- An error of a Misskey server while a page loads shows the page for a
  failure of mikao, and is logged as one. These pages need one that says
  what is wrong with the server.
- Servers can turn off the local and global timelines.
- Converting Misskey's notes to `internal/web/pagedata/note.go` fills in
  the URLs of the server's own emoji with `emojiURLs`, sorts the reactions
  and leaves no slice or map nil. A remote note without `url` has `uri`.
- The policy blocks media over plain HTTP, so those of the local
  instances do not show. Allowing the hosts in `MIKAO_DEV_MISSKEY_HOSTS`
  would change that.

## Depends on

Nothing.

## Done when

- Browser test on a local instance.
