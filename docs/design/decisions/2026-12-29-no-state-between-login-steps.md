# 2026-12-29: nothing is remembered between password and code

If a user has a second login step, a login with the right password and no
code is refused. The browser then sends the name, the password and the code
together. The page keeps the password in its form until then.

Rejected: a token for somebody who has passed the first step. It would have
to be bound to the browser, expire soon and be good for nothing else, and
each of these can be forgotten. It could not be in Redis, which mikao can do
without, so it would be a table and one more kind of cookie. If the password
is changed or the user disabled between the two steps, the token would have
to notice.

Cost: the password is hashed twice for each such login, and the first
answer tells that the password was right. A token would tell the same.
