# scheduler

Add scheduled posts: service, scheduler, page and `mikao schedule`.

## Why

Scheduling is part of the first version.

## Scope

- States, claiming, editing, cancelling, resolving unknown outcomes.

## Design notes

- design.md section 7. `RemoveConnection` and `DeleteUser` must cancel the
  scheduled posts.
- `service.Post` is what to store. `Check` finds mistakes when a post is
  scheduled, and `post` of the account with `newNote` sends it: the
  scheduler has states of its own, and needs no key.
- `Composer` in `web/src/notes` writes the content.

## Depends on

- `note-actions`

## Done when

- Killing the server while sending never leads to a second post.
- Two schedulers do not send the same post.
