# limits-per-user

Limit how many connections a user can have, and how many servers mikao
asks at the same time.

## Why

Users choose the servers mikao talks to, and can run any number of
their own. Everything else a user can make mikao keep or do is limited.

## Scope

- A limit on the connections of a user, as a system setting.
- A limit on the calls for server details and emoji that run at once,
  per user and in all. Each may read an answer of 16 MiB, and goes on
  when the browser has left.

## Design notes

- design.md section 5, Per server, and section 8, Redis, which say what
  is not limited yet.
- Existing connections beyond a lowered limit stay.

## Depends on

- `web-connections`

## Done when

- A test with servers that answer slowly and at length shows that memory
  stays bounded and that other users are still served.
