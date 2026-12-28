# TODO

Open work for mikao. Each item is one row in this file plus one detail
file under [todo/](todo/). The design these items implement is in
[design.md](design.md). An item updates the design sections it touches,
and each decision it makes is a new file under
[design/decisions/](design/decisions/).

## Working with items

- An item has a short name in lowercase with hyphens. Commits and other
  documents refer to it by that name.
- Its row here is one sentence. Reasons, scope, dependencies and the
  conditions for being done are in `todo/<name>.md`; copy the headings
  of an existing file for a new one.
- Rows are in working order. An item may only depend on rows above it.
- The last commit that completes an item deletes its row and file, and
  its name from the dependencies of others. Git keeps the history.
- An item that turns out to be partly done is cut down to what is left.
  One that is dropped is deleted with the reason in the commit message.
- `scripts/check-todo.py` checks rows, files and dependencies against
  each other.

## Foundation

- [`go-skeleton`](todo/go-skeleton.md): Set up the Go module, the `mikao` command, the dockerized Makefile and the development stack with PostgreSQL and Redis.
- [`database-base`](todo/database-base.md): Add migrations with goose, typed queries with sqlc on pgx, and a test helper giving each test its own database.
- [`frontend-skeleton`](todo/frontend-skeleton.md): Set up the React application, its Vite builds and the Node renderer, and serve pages from Go with a client-rendered fallback.
- [`misskey-dev`](todo/misskey-dev.md): Run two local Misskey instances with scripted accounts and access tokens for development and tests.

## Identity

- [`users-roles`](todo/users-roles.md): Add users, roles and permission checks to the service layer, with password hashing and the audit log.
- [`cli-users`](todo/cli-users.md): Add `mikao bootstrap`, `mikao user` and `mikao audit`.
- [`web-login`](todo/web-login.md): Add login, logout, sessions and the account settings page.
- [`web-admin-users`](todo/web-admin-users.md): Add the administration pages for users and the audit log.
- [`system-settings`](todo/system-settings.md): Add system settings, their page and `mikao settings`.

## Misskey access

- [`netguard`](todo/netguard.md): Add the guarded HTTP and WebSocket dialer for hosts named by users.
- [`misskey-client`](todo/misskey-client.md): Add the Misskey API client with typed answers, errors and rate limit handling.
- [`connections`](todo/connections.md): Add connecting, checking, disabling and removing Misskey accounts in the service and on the command line.
- [`web-connections`](todo/web-connections.md): Add the pages for one's connections, MiAuth, the account switcher and the administrators' view.
- [`cache`](todo/cache.md): Cache Misskey answers in Redis, per server or per connection.

## Using an account

- [`note-display`](todo/note-display.md): Render notes, MFM, custom emoji, media, polls and content warnings.
- [`timelines`](todo/timelines.md): Add the home, local, social and global timelines and the thread page, with `mikao timeline` and `mikao note show`.
- [`note-actions`](todo/note-actions.md): Add posting, replying, renoting, quoting, deleting, reacting and voting, with attachments and visibility.
- [`profiles`](todo/profiles.md): Add profiles with notes, followers and following, follow, unfollow and follow requests.
- [`notifications`](todo/notifications.md): Add the notifications page, the unread mark and `mikao notifications`.
- [`live-updates`](todo/live-updates.md): Stream new notes, note changes and notifications to open pages and to `--follow`.
- [`scheduler`](todo/scheduler.md): Add scheduled posts: service, scheduler, page and `mikao schedule`.

## Finishing

- [`production-stack`](todo/production-stack.md): Add the production compose file, image, secrets in files and a setup guide.
- [`totp-login`](todo/totp-login.md): Add TOTP as a second login step (optional).
