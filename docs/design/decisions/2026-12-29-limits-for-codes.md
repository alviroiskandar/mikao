# 2026-12-29: codes have a limit per day as well

Of a million codes, three are right at any time. Somebody who knows the
password and may guess 10 times in 15 minutes, as for passwords, finds one
within a year with a probability of about two thirds. With 30 guesses a day
as well, it is about 3 %.

These limits count only after the right password, apart from those for
logins. A known browser has its own, so whoever knows the password cannot
keep the user out of it. For the same reason, turning the second step on
makes mikao forget the user's other browsers: each would be another 30
guesses a day for somebody who has logged in there with the password alone.

Rejected:

- Only the limits for logins. The one per name allows 100 guesses in 15
  minutes, since strangers can use it up.
- Locking the user after a number of wrong codes. Whoever knows the password
  could lock its user out for good.

Cost: while somebody who knows the password goes on guessing, the user can
log in only with a known browser, and has to change the password there. If
mikao runs without Redis, a restart forgets the guesses.
