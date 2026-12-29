# 2026-12-30: pages ask for the photos of mentions themselves

A mention shows the photo of the user, as in Misskey. Misskey and the forks that
mikao supports have it under an address with the name, `/avatar/@name@host`, so
the page needs nothing more. The address is on the account's own server, which
knows what the account reads anyway.

Mastodon has no such address, and a post tells the names of those whom it
mentions, but not their photos. So a page asks mikao for them, with the ids and
after it shows. This is one call to the server for up to 40 users.

Rejected:

- Finding the photos before a page is sent. Each page would wait for another
  call, for something that it can do without.
- Asking for each user alone. A timeline with 30 mentions would use a tenth of
  the calls that a token has in five minutes.
- Taking them from the servers of the users. Each would learn who reads what.
- Mentions without photos on Mastodon. Names alone are harder to tell apart, and
  the photo is what Misskey's users know.
