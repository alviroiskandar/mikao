# 2026-12-28: settings limit new connections only

`allowed-servers`, `new-connections` and `connections-per-user` are asked
when an account is connected. A connection that exists goes on working
when its server is taken off the list or the limit is lowered, and may
get another key for the same account.

Rejected: applying the list to every use of a connection. A mistyped list
would cut off all users at once, and their scheduled posts would fail.
What a superadmin wants to end can be disabled or removed, which the
owner sees and the audit log records.

Cost: taking a server off the list does not end what goes on there. Its
connections have to be disabled as well.
