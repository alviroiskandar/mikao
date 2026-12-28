# 2026-12-28: only superadmins read the audit log

Admins cannot read the audit log at all.

Rejected: showing them the entries about users of role `user`. Roles
change, so an entry about today's `user` may date from when they were an
administrator, and the entries name superadmins, whom admins otherwise
do not see. Storing the role with every entry would solve the first but
not the second. This can be opened later; what has been shown cannot be
taken back.
