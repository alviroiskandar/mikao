# scheduler

Add scheduled posts: service, scheduler, page and `mikao schedule`.

## Why

Scheduling is part of the first version.

## Scope

- States, claiming, editing, cancelling, resolving unknown outcomes.

## Design notes

- design.md section 7. `RemoveConnection` and `DeleteUser` must cancel the
  scheduled posts.
- Restoring a backup brings back posts that have been sent since. Decide
  what happens to those whose time has passed: `restore.sh` in
  `deploy/production` can change the database before the server sees it.

## Depends on

- `note-actions`

## Done when

- Killing the server while sending never leads to a second post.
- Two schedulers do not send the same post.
