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

## Depends on

- `timelines`

## Done when

- Integration tests with a locked account.
