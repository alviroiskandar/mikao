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
| `/api/v1/pages/<path>`           | the view of the page at `/<path>`, as JSON |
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
  not log request bodies, nor error messages, which may quote them.
- Times are rendered absolutely in UTC and become relative after React
  has taken over the page, so that both renderings agree.
- The browser keeps the document while navigating. If it cannot get or
  doesn't know the next page, it loads the document instead. After an
  upgrade that changes the data of a page it knows, an open tab shows
  the new data with the old component until it is reloaded.
- The theme is kept in a cookie, so that Go can write it into the
  document and the page never appears in the wrong colours.
- The files for the browser are part of the binary. Their names contain
  a hash of the content, so browsers may keep them for good.

### Adding a page

1. Define the page's data in `internal/web/pagedata`, with its name, and
   list it in `Pages`. Run `make web-types`, which writes the TypeScript
   types. It is sent to the reader's browser, all of it.
2. Write its component in `web/src/pages/` and enter it, with its title,
   in `web/src/pages.tsx`. The type check fails until that is done.
3. Add examples of its data to `web/test/pages.ts`. The tests render
   each on the server and in the browser and compare the two.
4. Register its URL with `handle` in `internal/web`, with a function
   that loads the data. It returns `errNotFound` for what doesn't exist
   or isn't the reader's to see. This serves the document and the JSON.

A page is private, that is not indexed and not stored, unless the
function gives it a canonical path. Components link to other pages with
`Link`, use classes instead of `style`, which the content security
policy blocks, and give the same result on the server and in the
browser until an effect has run.

## Search engines

Only pages mikao publishes about itself are open to search engines, and
they are rendered with title, description and canonical URL. The
origin is configured, never taken from the request. Everything behind
the login is sent with `noindex` and `Cache-Control: no-store`.
Content read with a user's key never appears on a public page.

## Untrusted content

Everything from Misskey is written by strangers.

- Misskey's markup (MFM) is parsed with `mfm-js` into React elements.
  HTML from Misskey is never inserted.
- Links open only for `http` and `https`.
- A strict content security policy allows scripts from mikao only.
  Documents contain no script of their own, so it needs no nonce. The
  embedded view is data the browser doesn't run, escaped so that no text
  in it can end its element.
- Images and videos load directly from their servers without a referrer.
  Those servers thus see the reader's address, as with Misskey's own
  client when it loads from another server. Proxying would hide it but
  make mikao carry all media.

The frontend of Misskey is licensed under the AGPL. No code is copied
from it. `misskey-js` and `mfm-js` are separate MIT-licensed libraries.
