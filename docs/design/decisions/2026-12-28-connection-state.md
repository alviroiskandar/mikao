# 2026-12-28: what stops a connection is stored as separate facts

A connection has three marks: disabled by its owner, disabled by an
administrator, key refused by Misskey. The state is derived from them.

Rejected: one column with the state. Whatever is written last hides the
rest. A disabled connection whose key is refused would become invalid,
and a new key would then make it active, against the administrator who
disabled it. An administrator who enables a connection would also undo
that its owner had disabled it.
