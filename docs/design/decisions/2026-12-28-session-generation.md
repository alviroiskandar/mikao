# 2026-12-28: a number on the user ends their sessions

Each user has a number that goes up when their sessions must end. A
session stores the number it began with and is valid only while the two
are equal.

Rejected: deleting the user's sessions in the same transaction. A login
that has verified the old password but not yet stored its session would
survive that, and every later operation that ends sessions would have to
know where they are kept.

Cost: ended sessions stay in the table until they expire, and lists of
sessions have to leave them out.
