# 2026-12-28: a server is a public name with any port

Users name a Misskey server by its public DNS name. IP addresses are
refused, public ones too: Misskey servers know each other by name, so an
address given by number is a mistake or an attack, and refusing all of
them leaves no odd notation to misread.

Names without a dot and under reserved domains such as `internal` and
`local` are refused before any lookup, so that nobody can find out which
of them exist. Other names that only an internal DNS server knows cannot
be recognized: the answer tells whether they exist, not their address.

Allowing only port 443 was rejected, because a Misskey server's URL may
contain another port. The price is that mikao can be made to open a
connection to any port of a public address, as anyone on the internet
can. Without a valid certificate for the name, it sends nothing but the
TLS handshake.
