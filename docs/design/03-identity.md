# 3. Identity

## Roles

| Action                                     | user | admin | superadmin |
|--------------------------------------------|------|-------|------------|
| Use one's own Misskey accounts             | yes  | yes   | yes        |
| Create, edit, disable, delete `user` users | no   | yes   | yes        |
| The same for `admin` and `superadmin` users| no   | no    | yes        |
| Change a user's role                       | no   | no    | yes        |
| View, disable, remove others' connections  | no   | of `user` users | yes |
| Read and change system settings            | no   | no    | yes        |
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
  Nor does anybody turn off their own second login step as an
  administrator.
- Whoever is refused is refused before a password is hashed, so that they
  cannot keep logins waiting.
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
- In the web interface mikao makes up the password of a new user and of
  a reset ([decision](decisions/2026-12-28-generated-passwords.md)). The
  administrator sees it once, to pass it on. It is not stored or logged,
  and the page forgets it when it is left.
- A session is a random token in the cookie `__Host-mikao-session`
  (`Secure`, `HttpOnly`, `SameSite=Lax`). PostgreSQL stores only its
  SHA-256. Every login and every change of one's password gives a new
  one.
- A session ends after 7 days without use, and after 30 days in any
  case, which is what NIST SP 800-63B-4 recommends for one factor. With a
  second one it is the same. Its
  last use is written every 5 minutes at most. A user has at most 50; a
  further login ends the one unused for longest.
- An open page of an account has a stream (section 5), which counts as use
  of the session, as the request for unread notifications does. The browser
  closes it after a minute in the background. So a session does not end for
  lack of use while a tab shows. When a session ends in any way, its streams
  do too, at once or after 30 seconds at the latest.
- Users see their sessions, with the browser and address of the last
  use, and can end one or all others.
- Changing a password or role, turning the second login step on or off, or
  disabling or deleting a user, ends their sessions. A session stores the number `session_generation` its
  user had at the login, and is valid only while the user exists, is
  enabled and still has that number. Each of these changes raises it
  ([decision](decisions/2026-12-28-session-generation.md)).

### The second step

Users can turn on a second login step: a code from an authenticator app
(TOTP, RFC 6238). It is off unless they do, and nobody is made to.

- `StartSession` asks for the code in the transaction that stores the
  session, so no caller can leave it out. Until then nothing has begun, and
  one learns only that the password was right and that a code is needed.
- Nothing is remembered between the password and the code
  ([decision](decisions/2026-12-29-no-state-between-login-steps.md)). The
  first request is refused with `code_required`, and the second has the
  name, the password and the code.
- Codes have six digits and steps of 30 seconds, with SHA-1, as every app
  supports. The clocks may differ by one step. Each code works once: the
  step of the last one is locked, compared and stored in that transaction,
  and older ones are refused too.
- Ten recovery codes stand in for the app. They have 120 random bits, so
  their SHA-256 is enough to store. Each is deleted when it is used. Users
  see how many are left, and are told after a login that leaves three or
  fewer.
- Setting it up takes the password. mikao makes up a secret and stores
  nothing until the browser sends it back with the password and a code that
  fits. The recovery codes are shown then, once.
- A change of the password, new recovery codes and turning it off take the
  password and a code, though the session has passed both already.
  Otherwise somebody with an open session and the password would get further
  sessions, or be rid of the second step.
- Turning it on ends all sessions, which began without it, and makes mikao
  forget the user's other browsers (see Throttling). The user goes on in a
  new session.
- Whoever may reset a user's password may also turn the step off, and the
  command line may for everybody. That is for users who have lost both the
  app and the recovery codes. Resetting the password leaves it on.
- Administrators see whether it is on, and not how many codes are left.
- The secret is encrypted like access tokens, bound to the user
  ([section 4](04-misskey-accounts.md)). If its key is lost, the user still
  needs the second step, and has the recovery codes for it
  ([decision](decisions/2026-12-29-lost-secrets-of-apps.md)).

### Cookies and plain HTTP

There is one kind of cookie, also in development. Chromium and Firefox
treat `http://localhost`, `*.localhost` and `127.0.0.1` as secure and
keep it. WebKit, and so probably Safari, does not: it needs HTTPS.
Anywhere else a login over plain HTTP cannot last. The login page says
so, and `MIKAO_ORIGIN` is refused if it is `http` for another host.

### Requests from other sites

One check in front of all routes refuses requests that change something
and don't come from mikao's own origin, as well as WebSocket upgrades.
It is that of Go's `net/http`: browsers say in `Sec-Fetch-Site` where a
request comes from, and for older ones the host in `Origin` is compared
with the one asked for. If `MIKAO_ORIGIN` is set it is accepted too, for
a proxy that changes the host. A request with neither header does not
come from a browser that could be tricked, and passes.

So the methods GET and HEAD must never change anything.

### Throttling

Wrong passwords and codes are counted for 15 minutes from the first one, or
for a day where the table says so; waiting always helps, and trying again meanwhile makes nothing worse. An attempt
is counted before the password is verified and taken back unless it was
wrong, so that attempts at the same time cannot slip through.

| Attempt                           | Counted per          | Limit |
|-----------------------------------|----------------------|-------|
| login                             | client address       | 20    |
|                                   | user name            | 100   |
| login in a known browser          | browser              | 10    |
| current password, when changing it| user                 | 10    |
|                                   | client address, apart from logins | 20 |
| code, after the right password    | user                 | 10, and 30 in a day |
| the same in a known browser       | browser              | 10, and 30 in a day |
| code, when changing something     | session              | 10, and 30 in a day |

- A browser is known to a user who has logged in with it in the last 90
  days. It keeps a second random token for that, `__Host-mikao-browser`,
  also after the logout. Strangers can thus use up the limit of a name,
  but not keep its user out of their own browser
  ([decision](decisions/2026-12-28-known-browsers.md)).
- Somebody who knows the password can use up the limit for codes, but not
  that of a known browser either. Strangers without it never get that far
  ([decision](decisions/2026-12-29-limits-for-codes.md)). Recovery codes
  count like those of the app, and a wrong code counts as a failed login
  too.
- IPv6 addresses count per /64, which is what one client usually has.
- The address is that of the connection. Only if that belongs to a proxy
  in `MIKAO_TRUSTED_PROXIES`, `X-Forwarded-For` is read, from the right
  up to the first address that is not one of them. The proxy must append
  to that header or replace it.
- Unknown names are counted like others, and a refusal says the same for
  them.

## Audit log

Logins, changes to users, connections and settings, and every use of a
Misskey account from the command line are recorded with actor, subject
and time. Keys, passwords and note texts are never recorded.

- Entries hold copies of the names, so they stay readable after the
  actor or the subject has been deleted.
- Only superadmins read it
  ([decision](decisions/2026-12-28-audit-log-readers.md)).
- Replacing the keys that encrypt what is stored is recorded as well.
- The entry of a changed setting has the old and the new value.
- The entry of a login has the address it came from. If there was a second
  step, it says whether that was the app or a recovery code.
- A failed login is not recorded: strangers could fill the log, and
  people type passwords into the field for the name.
