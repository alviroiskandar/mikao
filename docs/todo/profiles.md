# profiles

Add profiles with notes, followers and following, follow, unfollow and
follow requests.

## Why

Needed to look at people and decide whom to follow.

## Scope

- Own and others' profiles, service, API, pages and commands.

## Design notes

- `profile` and `profileByName` of the account from `useConnection` answer
  from the cache. Call `changed` after following, unfollowing and
  answering a follow request; design.md section 5.
- Following and unfollowing are limited per hour by Misskey.

- `notes` of the account reads the notes of a user as it does timelines,
  and `PagedNotes` shows them. Entries of followers have ids of their own
  for paging.
- The user of a profile gets the emoji of their name through a
  `completion`, and `api.NewMisskeyUser` presents them.

## Depends on

Nothing.

## Done when

- Integration tests with a locked account.
