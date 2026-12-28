# 2026-12-28: administrators cannot use others' accounts

Admins manage only users of role `user`. In the web interface, admins
and superadmins can view, disable and remove a Misskey connection, but
not read or post through it.

Rejected: letting admins manage every user, which would let them take
over a superadmin; and letting administrators act as any user, which
would expose private notes without need. The command line can still do
so, since whoever runs it already holds the database and its key.
