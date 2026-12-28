# 2026-12-28: Known browsers are throttled on their own

A login leaves a second random token in the browser, which outlives the
session. PostgreSQL stores its SHA-256 with the user. Failed logins of
that user in that browser count only against the browser itself, and
those of others don't affect it.

A limit per user name is needed against guesses from many addresses. By
itself it gives every stranger the power to keep a user out: whoever has
a few addresses uses it up again as soon as it is free.

Rejected:

- No limit per name. Passwords have at least 15 characters, so guessing
  them is hopeless, but not trying those that leaked elsewhere.
- A growing delay per name. It is the same limit in another form.
- Exempting addresses the user has logged in from. Phones change theirs
  all the time, and strangers behind the same address would be exempt.
- Keeping the tokens in Redis, which may lose them at any time.

Cost: one more cookie and table. While somebody uses up the limit of a
name, its user cannot log in with a browser that is new or has been
unused for 90 days, or for the first time at all. Sessions that exist go
on. A browser stays known when the password changes, so somebody who once
knew the password keeps a few guesses of their own until it is
forgotten.
