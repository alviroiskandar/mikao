# 3. Identity

## Roles

| Action                                     | user | admin | superadmin |
|--------------------------------------------|------|-------|------------|
| Use one's own Misskey accounts             | yes  | yes   | yes        |
| Create, edit, disable, delete `user` users | no   | yes   | yes        |
| The same for `admin` and `superadmin` users| no   | no    | yes        |
| Change a user's role                       | no   | no    | yes        |
| View, disable, remove others' connections  | no   | of `user` users | yes |
| Change system settings                     | no   | no    | yes        |
| Read the audit log                         | no   | no    | yes        |

- An administrator never reaches accounts of the same or a higher role.
  Otherwise an admin could reset a superadmin's password and take over
  the installation.
- In the web interface, administrators see that a Misskey connection
  exists and its state. They cannot read or post through it, and no one
  is ever shown its key. Nor can they connect an account for somebody
  else or replace a key.
- For one's own connections everybody is the owner and nothing more. If
  an administrator has disabled a superadmin's connection, another
  superadmin or the command line has to enable it.
- Administrators see only the users they may manage, and everybody sees
  themselves. Any other user is "not found", the same as one that does
  not exist. "Not allowed" is only said about a user the actor can see,
  or where no user is concerned. One thing does show: a name that is
  taken cannot be used, even if its owner is hidden.
- Only superadmins can edit, disable or delete themselves.
  Nobody resets their own password: it is changed, with the current one.
- The last enabled superadmin cannot be disabled, deleted or demoted,
  not even from the command line or by two requests at once.
- The first superadmin is created with `mikao bootstrap`, which refuses
  once there is one.
- The command line may do what a superadmin may.

## Names

A user name has 1 to 32 ASCII letters, digits, dots, hyphens and
underscores, and begins with a letter or digit. No two differ only in
case. Names in other scripts are not possible: some of their letters
look the same as Latin ones, and a user could pass for another.

## Logins

- Passwords are hashed with Argon2id, with the parameters RFC 9106
  recommends for limited memory (64 MiB, 3 passes, 4 lanes). They are
  stored in the hash; a login replaces a hash that has others.
- At most two hashes are computed at once, since each takes 64 MiB. The
  others wait.
- A password has at least 15 characters and at most 1024 bytes, without
  rules on what they are. NIST SP 800-63B-4 asks for that where the
  password is the only factor. It is normalized to NFC first.
- An unknown name, a disabled user and a wrong password give the same
  error after the same work. If the parameters are ever raised, users
  who have not logged in since still have a cheaper hash, and differ.
- There is no mail, so a forgotten password is reset by an administrator
  or on the command line.
- A session is a random token in a `__Host-` cookie (`Secure`,
  `HttpOnly`, `SameSite=Lax`). PostgreSQL stores only its SHA-256.
- Changing a password or role, or disabling or deleting a user, ends
  their sessions. A session stores the number `session_generation` its
  user had at the login, and is valid only while the user exists, is
  enabled and still has that number. Each of these changes raises it
  ([decision](decisions/2026-12-28-session-generation.md)).
- Failed logins are throttled per user name and per client address.
- Requests that change state, and WebSocket upgrades, must come from
  mikao's own origin.

## Audit log

Logins, changes to users, connections and settings, and every use of a
Misskey account from the command line are recorded with actor, subject
and time. Keys, passwords and note texts are never recorded.

- Entries hold copies of the names, so they stay readable after the
  actor or the subject has been deleted.
- Only superadmins read it
  ([decision](decisions/2026-12-28-audit-log-readers.md)).
- Replacing the keys that encrypt access tokens is recorded as well.
- A failed login is not recorded: strangers could fill the log, and
  people type passwords into the field for the name.
