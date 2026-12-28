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

- An administrator never reaches accounts of the same or a higher role.
  Otherwise an admin could reset a superadmin's password and take over
  the installation.
- In the web interface, administrators see that a Misskey connection
  exists and its state. They cannot read or post through it, and no one
  is ever shown its key.
- The last enabled superadmin cannot be disabled, deleted or demoted.
- The first superadmin is created with `mikao bootstrap`.

## Logins

- Passwords are hashed with Argon2id. There is no mail, so a forgotten
  password is reset by an administrator or on the command line.
- A session is a random token in a `__Host-` cookie (`Secure`,
  `HttpOnly`, `SameSite=Lax`). PostgreSQL stores only its SHA-256.
- Changing a password or role, or disabling a user, ends their
  sessions.
- Failed logins are throttled per user name and per client address.
- Requests that change state, and WebSocket upgrades, must come from
  mikao's own origin.

## Audit log

Logins, changes to users, connections and settings, and every use of a
Misskey account from the command line are recorded with actor, subject
and time. Keys, passwords and note texts are never recorded.
