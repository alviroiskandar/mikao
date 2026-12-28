# 2026-12-28: the proxy has a fixed address in a small network

mikao must know its proxy's address, or strangers can lock everybody out
or claim any address. The network between the two is a /29 whose first
three numbers `init.sh` picks at random and writes into `.env`. Caddy and
mikao have fixed addresses in it. Without Caddy, mikao trusts the address
that the host has in its network, from which connections to the published
port come.

Rejected:

- Trusting all private networks. A client in one, such as the operator's
  own, could then claim any address.
- Letting Docker pick the network. Its address is known only after it was
  made, and can change whenever it is made anew.
- A name instead of an address in `MIKAO_TRUSTED_PROXIES`. mikao would
  have to look it up again and again, and what to do when that fails is
  either unsafe or an outage.
- One network written in the file. A second installation on the same host
  could not start.

Cost: the network may already be in use elsewhere, which the guide says
how to change.
