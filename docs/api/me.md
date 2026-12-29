# One's own user

Logging in and out, and what one can change about one's login. How
cookies and sessions work is in the [README](README.md#logging-in).

The list of sessions, whether the second login step is on, and how many
recovery codes are left are only in the [data of the
page](pages.md#data) `/settings/account`.

## Session

### `POST /api/v1/login`

Begins a session. Everybody may call it.

| Field      | Type   | Meaning                                            |
|------------|--------|----------------------------------------------------|
| `name`     | string | of the user, with any capitals                     |
| `password` | string |                                                    |
| `code`     | string | from the authenticator app, or a recovery code. Needed only after `code_required`. Spaces and hyphens do not matter |

Answers `204` with the cookies, or `200` with a
[RecoveryCodesLeft](#recoverycodesleft) if a recovery code was used.
Each code works once.

A session that the request had before ends.

Errors: `wrong_login`, `code_required`, `wrong_code`, `throttled`. A
wrong code also counts as a failed login.

```http
POST /api/v1/login

{"name": "alice", "password": "..."}
```

```http
403 Forbidden

{
  "error": {
    "code": "code_required",
    "message": "A code from your authenticator app is needed as well."
  }
}
```

```http
POST /api/v1/login

{"name": "alice", "password": "...", "code": "..."}
```

```http
200 OK

{"recoveryCodesLeft": 9}
```

#### RecoveryCodesLeft

| Field               | Type   | Meaning                                   |
|---------------------|--------|-------------------------------------------|
| `recoveryCodesLeft` | number | how many recovery codes the user still has |

### `POST /api/v1/logout`

Ends the session and removes its cookie. Everybody may call it: without
a session it succeeds too. Open streams of the session end.

Answers `204`.

```http
POST /api/v1/logout
```

```http
204 No Content
```

### `DELETE /api/v1/me/sessions`

Ends all sessions of the user but the one in use.

Answers `204`.

```http
DELETE /api/v1/me/sessions
```

```http
204 No Content
```

### `DELETE /api/v1/me/sessions/{id}`

Ends one session of the user, which can be the one in use.

Answers `204`. The error is `not_found` if the user has no such session.

```http
DELETE /api/v1/me/sessions/01a2bfa9-eaf7-7581-8274-3357b2b6623b
```

```http
204 No Content
```

## Password

### `PUT /api/v1/me/password`

Changes the password. All sessions of the user end. The one in use goes
on with the new cookie in the answer.

| Field      | Type   | Meaning                                            |
|------------|--------|----------------------------------------------------|
| `current`  | string | the password so far                                |
| `password` | string | the new one, with at least 15 characters and at most 1024 bytes |
| `code`     | string | from the app, or a recovery code. Needed if the second login step is on |

Answers `204`.

Errors: `wrong_password`, `code_required`, `wrong_code`, `throttled`,
and `invalid` for the new password.

If no answer comes, try to log in with the new password.

```http
PUT /api/v1/me/password

{"current": "...", "password": "..."}
```

```http
204 No Content
```

## Second login step

To turn it on, get a secret, put it into an authenticator app, and send
it back with a code of the app. All these operations take the password
again, and answer `wrong_password` or `throttled` like changing it.

### `POST /api/v1/me/totp/secret`

Makes up a secret for the app. Nothing is stored, and nothing changes
yet.

| Field     | Type   | Meaning      |
|-----------|--------|--------------|
| `current` | string | the password |

Answers `200` with an [AppSecret](#appsecret). The error is `totp_on` if
there is a second step already.

```http
POST /api/v1/me/totp/secret

{"current": "..."}
```

```http
200 OK

{
  "secret": "3UUHEZ3ONH76TA2C6AVRLX36O5VGDBET",
  "uri": "otpauth://totp/mikao.example:alice?secret=3UUHEZ3ONH76TA2C6AVRLX36O5VGDBET&issuer=mikao.example"
}
```

#### AppSecret

Whoever has it can make the codes. It is shown this once.

| Field    | Type   | Meaning                                              |
|----------|--------|------------------------------------------------------|
| `secret` | string | the secret, for typing                               |
| `uri`    | string | the same as an address for a QR code, with the name of the user and the host of mikao |

### `PUT /api/v1/me/totp`

Turns the second login step on. All sessions of the user end, but the
one in use goes on with the new cookie in the answer. mikao also forgets
the other browsers in which the user has logged in.

| Field     | Type   | Meaning                                             |
|-----------|--------|-----------------------------------------------------|
| `current` | string | the password                                        |
| `secret`  | string | the one from `POST /api/v1/me/totp/secret`          |
| `code`    | string | that the app shows now                              |

Answers `200` with [RecoveryCodes](#recoverycodes).

Errors: `totp_on`, and `invalid` if the code does not fit the secret.

If no answer comes, the second step may be on without anybody having
seen the recovery codes. Log in with a code of the app, and [make new
ones](#post-apiv1merecovery-codes).

```http
PUT /api/v1/me/totp

{"current": "...", "secret": "...", "code": "..."}
```

```http
200 OK

{
  "recoveryCodes": [
    "EU4I-KIQF-DMQV-V2PE-V2QV-UTDG", "5M7I-GSST-KZBP-Q5LZ-PJZD-L3R5",
    "2TTX-4BYO-OYSJ-BXX7-3RD7-P446", "KKUH-CUNL-JDVO-RNEE-XSWU-A4R5",
    "BCCK-XYV3-ATDY-RTD7-YITM-6TCL", "WZWL-SE6P-SQOX-UJMV-ACIR-UTNV",
    "WYYJ-3JBQ-5NEJ-ZJLT-FFHL-BINJ", "JMZ7-WPW7-VBTD-YNW7-YLW6-UR75",
    "MDTR-5UEU-CFBZ-DLTS-MQNY-2H76", "CE3T-6OTS-7VG6-K7F7-CDRZ-F3NS"
  ]
}
```

#### RecoveryCodes

| Field           | Type           | Meaning                               |
|-----------------|----------------|---------------------------------------|
| `recoveryCodes` | list of string | ten codes, each good for one use in place of the app. They are shown this once |

### `POST /api/v1/me/recovery-codes`

Makes new recovery codes. The old ones stop working.

| Field     | Type   | Meaning                                             |
|-----------|--------|-----------------------------------------------------|
| `current` | string | the password                                        |
| `code`    | string | from the app, or one of the recovery codes so far   |

Answers `200` with [RecoveryCodes](#recoverycodes).

Errors: `totp_off`, `code_required`, `wrong_code`.

```http
POST /api/v1/me/recovery-codes

{"current": "...", "code": "..."}
```

```http
200 OK

{
  "recoveryCodes": [
    "44WY-7CQL-CGRC-PPI3-QLJQ-72MP", "PILU-U3QP-4RVT-2ND2-QWPA-7RLA",
    "G4LZ-4VQB-DNK4-Z2GM-BZCV-YVLA", "IK3I-IXYL-SETD-VU6F-FSTG-YZLZ",
    "TBR3-PCSF-MRHK-WSRU-U3HP-G26T", "VIXE-4JW7-Z5LX-PJKY-ZHAA-75YA",
    "SPHD-ZYRI-XRNB-LNWW-555T-P33W", "IEOH-GWFT-4OZ4-FEPJ-SU6O-QQW3",
    "X4VC-BBOT-5KA5-KXGX-KGLH-BEHW", "6U4K-4BCC-DANS-G5UZ-N4AN-LLJE"
  ]
}
```

### `POST /api/v1/me/totp/disable`

Turns the second login step off. All sessions of the user end, but the
one in use goes on with the new cookie in the answer. It is not a
`DELETE`, as proxies may drop the body of one.

| Field     | Type   | Meaning                                             |
|-----------|--------|-----------------------------------------------------|
| `current` | string | the password                                        |
| `code`    | string | from the app, or a recovery code                    |

Answers `204`.

Errors: `totp_off`, `code_required`, `wrong_code`.

```http
POST /api/v1/me/totp/disable

{"current": "...", "code": "..."}
```

```http
204 No Content
```
