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
`Link`, and give the same result on the server and in the browser until
an effect has run.

They use classes instead of `style`. The content security policy blocks
style attributes in documents, and React does not repeat them when it
takes over the page. It does not block what scripts set, so values that
no class can name, such as a colour from a note, go through
`useBrowserStyle` and apply once React runs.

### Notes

`web/src/notes/` has the components for notes; whatever shows them
provides the path of the account's pages as `AccountPath`. Their data is
in `internal/web/pagedata/note.go`. The URLs of custom emoji are part of
it, also those of the account's server, for which Misskey refers to its
list of emoji.

Mentions lead to profiles in mikao. Hashtags lead to their page on the
account's server, since mikao has no search.

`make web-samples` shows samples of notes in a browser. They are the
ones the tests use, and not part of the build.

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
- Rendering blocks the renderer for everyone, so the length, depth,
  elements and effects of a text are limited. The limits count and don't
  measure time, since the server and the browser have to agree. Only the
  start of a long text is parsed until the reader asks for more. A text
  beyond Misskey's own limit shows without its markup.
- Whatever markup moves or enlarges is clipped to the box of its text.
  Animations need the reader not to prefer reduced motion, and are never
  fast enough to flash.
- Links open only for `http` and `https`. A link with a label also shows
  its host, whatever the label is, and an address shows as the browser
  understands it, with look-alike letters as `xn--`. Inside effects that
  move or hide things, links are text, as these could part a label from
  its host.
- What a content warning hides and sensitive files are not in the page
  until the reader asks, so nothing of them loads.
- A strict content security policy allows scripts from mikao only.
  Documents contain no script of their own, so it needs no nonce. The
  embedded view is data the browser doesn't run, escaped so that no text
  in it can end its element.
- Images and videos load directly from their servers without a referrer.
  Those servers thus see the reader's address, as with Misskey's own
  client when it loads from another server. Proxying would hide it but
  make mikao carry all media. The policy allows `https` only; without
  its image, a custom emoji shows as its name.

The frontend of Misskey is licensed under the AGPL. No code is copied
from it. `misskey-js` and `mfm-js` are separate MIT-licensed libraries.
