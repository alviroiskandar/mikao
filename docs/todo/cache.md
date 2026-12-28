# cache

Cache Misskey answers in Redis, per server or per connection.

## Why

Page loads would otherwise repeat the same calls and use up rate limits.

## Scope

- Server details, emoji lists, profiles.
- Working without Redis.

## Design notes

- design.md section 5. The connection is part of the key for everything
  read with a Misskey key.

## Depends on

- `connections`

## Done when

- A test shows two accounts on one server never share an answer.
