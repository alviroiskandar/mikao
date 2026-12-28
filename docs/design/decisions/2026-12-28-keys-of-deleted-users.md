# 2026-12-28: deleting a user revokes their keys afterwards

`DeleteUser` deletes the user and their connections in one transaction
and then asks the servers to revoke the keys, for 20 seconds each. It
returns the accounts whose key may still be valid, and whoever deleted
the user is told.

Rejected:

- Revoking first, as for a single connection. The deletion can still be
  refused, for the last superadmin, and a user who stays would have lost
  all their keys.
- Refusing to delete a user who has connections. A server that is gone
  for good would make more work for the administrator and protect
  nobody.
- Deleting the keys without revoking them. They would stay valid on the
  servers, where hardly anybody would look for them.

Cost: if mikao is stopped between the two steps, keys stay valid and
nobody is told. The audit log says how many connections the user had.
