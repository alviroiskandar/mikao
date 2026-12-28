# 2026-12-29: a lost encryption key does not turn the second step off

If `mikao key abandon` gives up the key of an app's secret, the secret is
deleted, but its user still needs a second step to log in. Recovery codes
are stored as hashes and don't need the key, so they work. Without one, an
administrator or `mikao user disable-totp` turns the step off, which the
audit log records for each user.

So whether a user needs the second step is a column of its own. It does not
follow from the secret.

Rejected:

- Turning the step off for these users. Whoever knows one of the passwords
  would be let in without a word to the user, and a key file is lost just
  when something has gone wrong.
- Refusing to give up a key that apps need. The connections that need the
  same key could not be repaired either.

Cost: users who kept no recovery codes are locked out until somebody helps
them.
