# 6. Web interface

## URLs

| URL                              | Page                                  |
|----------------------------------|---------------------------------------|
| `/`                              | public front page, or one's accounts  |
| `/login`                         | login                                 |
| `/a/<user>@<host>/home`          | home timeline; `local`, `social` and `global` likewise |
| `/a/<user>@<host>/notifications` | notifications                         |
| `/a/<user>@<host>/notes/<id>`    | a note and its thread                 |
| `/a/<user>@<host>/users/<acct>`  | a profile, with followers and following |
| `/a/<user>@<host>/scheduled`     | scheduled posts                       |
| `/settings/...`                  | one's own user and connections        |
| `/admin/...`                     | administration                        |
| `/api/v1/accounts/<user>@<host>/...` | JSON API and event stream         |

The account is always part of the URL. The session holds no "current
account", so tabs with different accounts cannot affect each other. An
account that is not the session user's own answers 404, the same as one
that does not exist.

Note and user ids are local to a Misskey server and are only ever used
together with the account they were read through. State kept in the
browser, such as drafts, is keyed by account too. The composer always
shows which account it posts from.

## Rendering

- One React application in TypeScript, built by Vite for the browser
  and for the renderer.
- The renderer receives page data and never a key or a session. It does
  not log request bodies.
- Times are rendered absolutely in UTC and become relative after React
  has taken over the page, so that both renderings agree.

## Search engines

Only pages mikao publishes about itself are open to search engines, and
they are rendered with title, description and canonical URL. Everything
behind the login is sent with `noindex` and `Cache-Control: no-store`.
Content read with a user's key never appears on a public page.

## Untrusted content

Everything from Misskey is written by strangers.

- Misskey's markup (MFM) is parsed with `mfm-js` into React elements.
  HTML from Misskey is never inserted.
- Links open only for `http` and `https`.
- A strict content security policy allows scripts from mikao only.
- Images and videos load directly from their servers without a referrer.
  Those servers thus see the reader's address, as with Misskey's own
  client when it loads from another server. Proxying would hide it but
  make mikao carry all media.

The frontend of Misskey is licensed under the AGPL. No code is copied
from it. `misskey-js` and `mfm-js` are separate MIT-licensed libraries.
