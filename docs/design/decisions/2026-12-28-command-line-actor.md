# 2026-12-28: who the audit log names for the command line

The command line is recorded as the operating system user of the
process, with the name that `MIKAO_OPERATOR` or `SUDO_USER` gives in
parentheses: `root (alice)`. The first comes from the kernel, the second
is a claim. In a container without an entry for the user, the first is
the number, as in `uid 1000`.

This helps honest administrators to see who did what. It is no evidence
against a dishonest one: whoever can run the command line holds the
database credentials and can write any entry.

Rejected:

- Only the user of the process. After sudo and `docker exec` everybody
  is the same one, and Docker does not tell a container who called it.
- `SUDO_USER` in place of the real user, which would let anybody appear
  as somebody else without a trace.
- `$USER`, to which the Go library falls back without a passwd entry. It
  looks like an answer from the system but is not.
- A login for the command line. It would have to work while there is no
  user yet, and could be bypassed with the credentials.
