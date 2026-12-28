# 2026-12-29: one application for each owner and Mastodon server

Mastodon gives a token to an application, which mikao has to register at each
server. It does so once for each user of mikao, server and address to come
back to, and keeps the application's secret encrypted like an access token.

If the same user of Mastodon approves the same application again, Mastodon
gives out the same token. It takes the secret to revoke one.

Rejected:

- One application for all users of mikao at a server. Two who connect the same
  account would share a token, and the end of one connection would end the
  other.
- One for each approval. Mastodon never removes applications, and allows an
  address five new ones in ten minutes.
- Tokens that somebody made in Mastodon's settings and pastes. mikao could not
  revoke them without the secret, nor see what they allow. The command line
  can have the server show a code to copy instead.

Within one user, two approvals can still give one token. So mikao looks
whether another connection of the user has a token before it revokes it, and
does one such thing at a time for a user on a server, with a reservation in the
database. Rejected for that:

- A lock of PostgreSQL. It would take a connection to the database for as long
  as a server takes to answer, and users choose the servers. A few slow ones
  would leave none for others.
- A lock in the memory of `mikao serve`. The command line is another process.
