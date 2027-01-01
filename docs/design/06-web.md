# 6. Web interface

## URLs

| URL                              | Page                                  |
|----------------------------------|---------------------------------------|
| `/`                              | public front page, or one's accounts; in advanced mode it leads to `/columns` |
| `/accounts`                      | one's accounts, in both modes         |
| `/columns`                       | [advanced mode](#advanced-mode): several accounts side by side |
| `/login`                         | login                                 |
| `/a/<user>@<host>/home`          | home timeline; `local`, `social` and `global` likewise. `?until=<id>` and `?since=<id>` show the notes before and after one |
| `/a/<user>@<host>/notifications` | notifications                         |
| `/a/<user>@<host>/tags/<hashtag>` | the notes with a hashtag that the server knows; `?until=` and `?since=` likewise |
| `/a/<user>@<host>/notes/<id>`    | a note and its thread; `?after=<id>` goes on with the replies |
| `/a/<user>@<host>/notes/<id>/reactions` | who reacted to a note; `?reaction=` for one kind |
| `/a/<user>@<host>/compose`       | writing a note; `?reply=<id>` and `?quote=<id>` for one about another |
| `/a/<user>@<host>/users/<acct>`  | a profile with the user's notes; `.../with-replies`, `.../followers` and `.../following` |
| `/a/<user>@<host>/follow-requests` | who asks to follow the account      |
| `/a/<user>@<host>/scheduled`     | scheduled posts; `.../<id>` for changing one, with `?all` all that were scheduled together |
| `/settings/account`              | one's password, second login step and sessions |
| `/settings/connections`          | one's connections; `.../miauth` is where servers send the browser back, also those of Mastodon |
| `/settings/...`                  | one's own user and connections        |
| `/admin/users`, `.../new`, `.../<id>` | users                            |
| `/admin/audit`                   | audit log                             |
| `/admin/connections`             | connections of the users one may manage, or with `?owner=<id>` of one user |
| `/admin/settings`                | system settings, for superadmins      |
| `/admin/...`                     | further parts of the administration   |
| `/api/v1/pages/<path>`           | the view of the page at `/<path>`, as [JSON](../api/pages.md) |
| `/api/v1/accounts/<user>@<host>/...` | [JSON API](../api/README.md); `.../stream` is a [WebSocket](../api/stream.md) |
| `/api/v1/login`, `/api/v1/logout` | begin and end a session              |
| `/api/v1/me/...`                 | JSON API for one's own user, and for [several accounts](../api/crossposts.md) at once |
| `/api/v1/admin/...`              | JSON API for the administration       |

The account is always part of the URL. The session holds no "current
account", so tabs with different accounts cannot affect each other. An
account that is not the session user's own answers 404, the same as one
that does not exist. That holds for administrators too.

An account can be spelled in several ways: with capitals, escapes, the
default port or Unicode in the host. A page redirects to the one that
mikao writes itself, so that tabs, history and bookmarks agree. The JSON
API accepts them all.

`<acct>` is a name, or `name@host` for a user of another server than the
account's. It has one spelling too (section 5), to which the others are
redirected. Most are recognized before the server is asked, but only its
answer tells the case of a username. `useAccountPages().user` makes links
that need no redirect, as far as the browser can know.

Note and user ids are local to a Misskey server and are only ever used
together with the account they were read through. State kept in the
browser, such as drafts, is keyed by account too: `accountStorage` in
`web/src/accounts.ts` stores it under the id of the connection, as two
users of mikao may have connected the same account in one browser. The
composer always shows which account it posts from.

## Rendering

- One React application in TypeScript, built by Vite for the browser
  and for the renderer.
- The renderer receives page data and never a key or the token of a
  session. It does
  not log request bodies, nor error messages, which may quote them.
- Times are rendered absolutely in UTC and become relative after React
  has taken over the page, so that both renderings agree.
- The browser keeps the document while navigating. If it cannot get or
  doesn't know the next page, it loads the document instead. After an
  upgrade that changes the data of a page it knows, an open tab shows
  the new data with the old component until it is reloaded.
- The theme is kept in a cookie, so that Go can write it into the
  document and the page never appears in the wrong colors.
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
   that loads the data. It gets the user who is logged in; others are
   sent to `/login?next=<path>` and come back afterward. It returns
   `errNotFound` for what doesn't exist or isn't the reader's to see.
   The service's errors can be returned as they are: not found, not
   allowed and bad input all show the page for "not found".
   This serves the document and the JSON. `handlePublic` is for the few
   pages that everybody may see; its function gets no user if there is
   none.

A page is private, that is not indexed and not stored, unless the
function gives it a canonical path. Components link to other pages with
`Link`, and give the same result on the server and in the browser until
an effect has run.

A component starts afresh on every page that is visited, also if the page
before had the same one. It keeps its state while the page is only
reloaded, as after a change.

### Going back, and there again

Pages of accounts stay in the memory of the document
([decision](decisions/2026-12-29-pages-in-memory.md)). One that was shown
before shows at once, by a link as well as by going back, at the place where
the reader left it. While it does, it is asked for again and goes on with the
answer. `PageCache` in `web/src/cache.ts` keeps them, and `useNavigation` in
`web/src/navigation.ts` shows them.

- **Which**: timelines, notifications, threads, profiles and their lists, follow
  requests and scheduled posts. Not the composer, and nothing without an account: settings and
  the administration ask no server, and mostly have what the reader is about to
  change. At most 20 pages, for 3 hours. The key is the id of the
  connection with the path and query, so several places in the history that
  lead to one page share it. Each entry of the history also has its place on
  the page, for pages that are not kept.
- **What**: the data of the page and what its components keep with `useKept` in
  place of `useState`. Not what surrounds it, such as the list of accounts,
  which is always as it was heard last.
- **Who may see it**: it shows at once only if the browser still names the same
  reader, which every logout and login in any tab changes, and mikao has proved
  the session within 75 seconds. An answer with a page proves it, the numbers of
  unread notifications do once a minute, and so does everything that a stream
  sends. Otherwise `GET /api/v1/accounts/<user>@<host>` is asked first. In any
  case it is asked while the page shows, which is quick, as it is only a query of
  the database. If the answer is no, the page is taken away and everything is
  forgotten. If there is none, it is asked for again every 10 seconds.
- **Failures**: if the server is down or limits calls, or mikao cannot be reached,
  the page stays. If the server says that there is nothing to show, for example as
  a note was deleted, the page says that instead.
- **Changes**: `send` and `sendAs` tell of everything that is changed
  (`web/src/happened.ts`), and a table in `cache.ts` says which pages that makes
  wrong. They are forgotten. An operation that is not in the table makes all pages
  of the account wrong, so a new one needs an entry only if it changes less. One
  that is about several accounts has no account in its path, and stands in a table
  of its own: what it makes wrong is so for all accounts. An
  answer that was asked for before a change does not count, and is asked for again.

**Pages that the reader has not been to** are loaded into the same memory
(`web/src/preload.ts`,
[decision](decisions/2026-12-30-pages-ahead.md)): half a second after a page of an
account shows, the notifications, the timelines and the profile of the account, and
then the first timeline of up to three others, two at a time. They show like
those that were left, and are asked for again then. A click on one that is
still on its way waits for it. This happens once for each account that the reader
turns to, only while somebody looks at the document, and not if the browser is
to save data. Nothing is marked as read by it: notifications count as read once
they were on the screen. The columns of advanced mode load only what they show.

A list goes on with the answer (`goesOn` of `useLoaded`) instead of beginning
again: its beginning becomes what the server has now, and the parts that were
loaded after it stay. New notes go above what one reads, or to the top of the
screen if that is where one was. If the answer does not reach the list, as after
hours, it takes its place at the top; further down, the list catches up like after
any gap ("Live updates"). `useOldNotes` knows of which notes nothing new was
heard, and asks for the part of the list with those that come onto the screen.

Every page that is kept has a small button at its top, `Refresh`, which loads it
anew. It turns while mikao is being asked, also without a click. If that fails, it
says that the page may be old, and the page stays.

A click on a link to the page that shows leads to its top. Links with `anew`, such
as "Go to the newest", show a page as if it had never been there.

The place on the page is restored on every page. It goes by the first element
with `data-anchor` on the screen, or the next one that is still there, since the
height of what comes before may have changed.

Nothing of this is stored in the browser, and a document that it had put aside is
loaded again.

They use classes instead of `style`. The content security policy blocks
style attributes in documents, and React does not repeat them when it
takes over the page. It does not block what scripts set, so values that
no class can name, such as a color from a note, go through
`useBrowserStyle` and apply once React runs.

### Pages of an account

Whatever has an account in its URL is registered with `page` or
`operation` of `accounts` in `internal/web/accounts.go`, and not with the
`handle` of pages or the API. They find the connection, which must be the
reader's own, and pass it on. A test asks every such route for somebody
else's account.

- The WebSocket of live updates is registered apart, in
  `internal/web/stream.go`, as it can answer only after it was accepted. It
  finds the connection in the same way.
- If the connection is disabled or has no valid key, every page of the
  account says so and leads to `/settings/connections`. The function that
  loads the page is not called then, unless it was registered with
  `pageInAnyState`, like that of the scheduled posts. If it returns the service's or
  Misskey's error for this, that has the same effect.
- An operation is called in every state, because some repair it.
- Somebody else may have logged in since a page was loaded, in another tab,
  who has connected the same account. The URL then leads to their connection.
  So `sendAs` in `web/src/api.ts` tells the id of the connection that the page
  shows, in the header `Mikao-Connection`, and `operation` refuses every change
  that does not have the right one. Only the id tells the two apart.
- The view says as `account` whose page it is. The header shows it, the
  title begins with it, and `AccountPath` and `useAccounts` give it to
  components.

The navigation of an account is in `web/src/frame/AccountNavigation.tsx`; an
entry there adds a part. Small screens have room for five. The timelines are
tabs on their pages, `web/src/pages/Timeline.tsx`: all that servers of this
kind have. If one is turned off, its page says so, since knowing that before
would cost a call for every page.

`Account.can` in the view says what mikao can do with the account
(`Abilities`, section 5). Components go by it, and leave out what is not
possible: parts of the navigation, buttons, the stream, the numbers of unread
notifications. If somebody opens the address of such a page, the page says that
it is not possible yet. `Account.lacks` has the permissions that a connection to a
Mastodon server needs another approval for: `NeedsApproval` then stands in place
of the buttons that would fail. `useWords` in `web/src/words.ts` has the words of the
account's server, such as post and boost for note and renote.

### Problems of a server

If the account's server fails or refuses while a page loads, the function
that loads it returns the error, and the reader gets the page
`server-problem`. It says in mikao's words what is wrong and from when on
a limit allows it, and can be loaded again.

- The message is the one of the JSON API for the same error, and so is
  the status, but for 409: for a page, the script takes that for a
  redirect, so it is 403.
- The log gets an entry about the server and not an error of mikao.
- Loading such a page ends after 30 seconds.

### The frame

`Frame` in `web/src/frame/` surrounds every page. Nobody shall act with the
wrong account, so it has the color of the account whose page it is, and
always shows the address, for colors repeat
([decision](decisions/2026-12-29-colors-of-accounts.md)). So do the composer
and the questions before an action, with `Acting`. Pages of no account have no
color.

There is one of everything in it, since the server does not know the size of
the screen, and `frame.css` arranges it:

| Width         | Account         | Navigation     | Other accounts   |
|---------------|-----------------|----------------|------------------|
| up to 699 px  | bar at the top  | at the bottom  | in a sheet       |
| 700 to 1079   | bar at the top  | at the side    | in a sheet       |
| from 1080 on  | at the side     | at the side    | always beside it |

The page takes all the width that is left, however wide the window is. Forms
of short fields and photos have limits of their own.

From 1400 pixels on, `PopularTags` stands at the right side of the pages of an
account, with the hashtags that are popular on its server. Like those in notes, they
lead to the page of the hashtag in mikao. The script asks for them, only while they show and
every 5 minutes at most, so no page waits for them. The columns of advanced mode
have no room for it.

The view of every page also has the reader's `accounts`, up to 200, for the
switcher. It consists of plain links to the home page of each account, which
can be opened in tabs. The switcher and the menu are `Popover`s, which open
without the script.

The document scrolls, and no element inside it does instead: going back, new
notes above and marking notifications as read go by what is on the screen. The
exception are the columns of advanced mode, and `ScrollerContext` in
`web/src/position.ts` tells components what scrolls.

### Advanced mode

`/columns` shows pages of several accounts side by side, as Misskey's deck
does. One can add, move, stack, resize and remove the columns. Its parts are in
`web/src/advanced/`, which browsers load only for this page
(`ColumnsPage.tsx`); `lazyPages` in `internal/web/assets.go` has the document
name its styles.

**Mode.** The menu has the switch. It is a cookie like the theme, so a phone
can stay simple while a large screen is not. All that it changes is what `/`
leads to and what the menu offers: the pages of accounts are the same in both
modes, with the same addresses.

**Accounts.** A column belongs to one account for good. Its head has the
color, and always the full address. `ColumnBody` gives the page in it an
`AccountsContext`, `AccountPath`, stream and so on of its own, so every
component finds the account of its column, and `sendAs` names that connection.
There is no button to write without a column, which would need an account that
is chosen elsewhere. What comes for another user or connection than the column
has is not shown; the document is loaded instead.

**Contents.** A column shows any page of its account, by `fetchView`, and the
components are those of simple mode. The document has only the heads, with a
link to each page for those without the script. The browser asks for what the
columns show, once a column is on the screen, for four at a time and two of each
account: ten columns would otherwise ask ten times at once. A server that does not
answer thus holds up the columns of its own account only.

**Pages in memory.** `useColumnPage` does for a column what `useNavigation`
does for a document, with the same `PageCache`: what was shown before shows at once
and is asked for again. So columns and simple mode go on with each other's pages.
Each column has its own copy of what the components keep. What is asked for again
waits for its turn like the rest.

**Logout.** When the browser hears that nobody is logged in any more, or somebody
else, in whatever tab, all columns become empty and say so. One with unsent text
stays, so that its author can copy it, but shows no other page. Their button loads
the document, as only that finds out who is logged in now.

**Links.** Those to pages of the same account open in the column, all others as
a page of mikao. The address stays `/columns`; where one has gone is in the
state of the history ([decision](decisions/2026-12-29-links-in-columns.md)).

**Live updates.** All columns of an account share one stream, which follows
several timelines. At most 8 accounts are live in a tab, those on the screen
first, as a user may have 20 streams. The menu of a column keeps an account
from being live, for a Misskey server shows it as online meanwhile, and several
accounts that come and go together can be linked by that. Columns that are not
live look for new notes once a minute, like any page without a stream.

**Notifications.** A column is on the screen while the reader looks at another
one. So its notifications are marked as read only after they have clicked,
scrolled or pressed a key there.

**Sizes.** Widths go in steps of 20 pixels and heights in twelfths, and
`columns.css` has a class for each. So the document comes in the right sizes
without inline styles, and nothing moves when the script takes over.

**Moving.** What a column shows is in an element that moves along with it, so
that texts, uploads and lists survive. Everything that dragging does can also be
done with the menu of the column or with keys: the arrows on the handle move a
column, and on a divider they resize.

**Small screens** show one column at a time, over the whole width. One swipes,
or uses the strip at the bottom. Stacks are taken apart and nothing is resized.

**Layout.** `layout.ts` has every change as a function from one layout to the
next. The server stores the result
([decision](decisions/2026-12-29-columns-on-the-server.md)); if another tab was
faster, `useLayout` applies the change to what is there now. What was not
stored stays on the screen, with a button to try again.

A column has the width of a small screen on a large one. So styles inside pages
of accounts must not ask for the width of the window; `columns.css` has what
differs, and container queries for `column`.

### Looks

- `web/src/style.css` has the colors as variables, those of accounts as the
  classes `hue-0` to `hue-7`, and what all pages share, such as buttons, tabs,
  notices and tables. Style sheets use the variables and no colors.
- Icons are those of Lucide, as components. They are for the eye only: every
  button has its words, which may be hidden where there is no room for them.
  An icon takes up to 500 bytes of a page, so nothing that a page can have
  hundreds of gets one.
- Buttons are at least 44 pixels high, but for reactions with 36, of which a
  note can have many. `main-button` is for what a page or a
  form is for, `bad-button` for what takes something away for good.
- `Table` shows its rows as lists on small screens.
- Emoji are pictures of Twemoji, which come as a font for all texts
  ([decision](decisions/2026-12-29-pictures-of-emoji.md)). What is known to be
  a single emoji gets the class `emoji-sign`.

### Notes

`web/src/notes/` has the components for notes; whatever shows them
provides the path of the account's pages as `AccountPath`. Their data is
in `internal/api/note.go`. The URLs of custom emoji are part of
it, also those of the account's server, for which Misskey refers to its
list of emoji.

Whatever shows notes on a page uses `NoteItem`. It adds the buttons,
which are all in `NoteActions` and offer only what the note allows, and
shows the note as it is now: what `useReportNote` was told of a change
or a deletion applies wherever the account has the note, also inside
others and on its other pages. `web/src/notes/memory.ts` keeps the last 500
changes of each account in the memory of the document. A note that was
asked for after a change was made shows as it came.

"Delete" is offered for what any account of the reader has written.
`writerOf` in `web/src/notes/original.ts` finds that out from the note and the
list of accounts, so a page costs no further call. It can be deceived, so the
question asks mikao for the original first and shows the start of that, with the
account that deletes it. What was deleted has one name for all accounts, made of
the server and the id there, and disappears from the pages and columns of all.
The question also lists what other accounts have posted together with the note,
to be deleted with it
([decision](decisions/2026-12-30-deleting-everywhere.md)).

`PagedNotes` shows any list of notes that goes on in both directions. It
takes the first part from the page's data, and more from an operation
that takes the same `until` and `since` and answers `api.NotePage`. Newer
notes are added above on request, and what the reader looks at stays
where it is.

`web/src/notes/list.ts` has the rules for such a list. Notes enter it
through `withNewer` and `withOlder` only. They keep out duplicates, refuse
notes that do not follow the end of the list, and hold 200 notes at most.
Beyond that, the other end is dropped, and its link loads it again.

`ReplyList` shows replies, with those to them inside. The page of a note
comes with two levels. The third and fourth are loaded in place, and
further ones are on the page of the note they reply to.

Links that add something in place are `LoadLink`s. They lead to a page
with the same, so timelines and threads can be read without the script.

Names, pictures and mentions of users lead to their profiles in mikao. The
link of a picture is hidden from keyboards and screen readers, which have
that of the name beside it. A mention shows the photo of the user (`Mention`).
Where the server has photos under the names of users (`photosByName`), it
needs no more than its text. Otherwise the page asks mikao for the photos of
all mentions together once it shows, and keeps them as long as the document. A
photo takes the same room before it is there, or if there is none. In moving
markup and beyond 50 in a text, a mention is a plain link, and in the label
of a link only text. Hashtags lead to their
page in mikao, which looks for new notes every minute, as a profile does.

Formulas in LaTeX, between `\(` and `\)` or `\[` and `\]`, become MathML
([decision](decisions/2026-12-29-formulas.md)). `web/src/notes/latex.ts` makes
the elements out of what the library has read, and lets through only the
elements, attributes and styles that it names. What is no formula, or takes too
much, shows as its source. The library is half as large as the rest of the
script, so browsers load it with the first formula they show. The script waits
for it before React takes over a page that comes with one.

`make web-samples` shows samples of notes in a browser. They are the
ones the tests use, and not part of the build. Those of posts of Mastodon
servers begin with hostile HTML in `internal/richtext/samples_test.go`, and
`make web-types` writes the trees for them.

### Photos and videos

`Media` shows the files of a note. A click on a photo or a video opens the
`Viewer` over the page, with that one and all others of the note: the photos
first, then the videos, as on the page, and also those behind "more files".
It is in `web/src/notes/viewer/`, and browsers load it with its first use.
Quotes and what a reply is about are notes with files of their own.

- Photos are links to the original. Without the script, or if the viewer
  cannot be loaded, they lead there, and clicks with Ctrl or the middle button
  open a tab at any time. The viewer has a link to the original, too.
- It is a modal dialog in the place of the note, so it has the color of the
  account, and works in a part of the page. The page behind it does not
  scroll. In the end, the focus returns to what was clicked.
- Escape, its button, a click beside the picture and going back close it. For
  the last one it adds an entry to the history with the name of the page's own
  (`useBack`, [decision](decisions/2026-12-29-entry-for-the-viewer.md)). So
  the navigation has to take two entries with the same name for the same page.
  Above another dialog, these close only the viewer.
- Only the shown file and those beside it are in the document. Until a photo
  has come, its preview shows in its place, and if it fails, the viewer says
  so.
- Videos have the controls of the browser and keep their place between page and
  viewer. They stop when one goes on or closes it. Only one that was playing in
  the page goes on by itself. In the page, a click on a video opens the viewer
  until it is played there
  ([decision](decisions/2026-12-29-clicks-on-videos.md)).

This is how it is operated:

| To                      | Mouse             | Keys           | Fingers  |
|-------------------------|-------------------|----------------|----------|
| go on or back           | buttons, dragging | left and right | swiping  |
| go to the first or last |                   | Home and End   |          |
| zoom                    | wheel, buttons    | `+` and `-`    | pinching |
| zoom in, or out again   | double click      | `0` for out    | two taps |
| move a zoomed photo     | dragging          | the arrow keys | dragging |

At the edge of a zoomed photo, the next step or swipe goes on. The keys belong
to the controls of a video while it has the focus. Photos show as a whole at
first, but are never enlarged for that, and "Full size" shows them as large as
a page would. `zoom.ts` has the arithmetic: what is under the pointer or
between the fingers stays there, and a photo cannot leave the screen. Over a
photo, wheel and fingers do not zoom the page; elsewhere the browser's own zoom
works. Another photo begins as a whole.

Screen readers hear which file shows, its description and how far it is
zoomed, and the dialog says with which keys it is operated.

### Reactions

Whoever shows a note with its buttons also has its reactions as buttons. A
click adds the same reaction, in place of one's own if there is one, and a
click on one's own removes it. Neither asks, as both can be undone.

- Only those are buttons that the account can use (`usable`, section 5). The
  others have no ground, and a reader without the script sees all like that.
- `useReacting` does this for the reactions, the picker and the button
  "Remove Reaction". A note takes one change at a time: further clicks do
  nothing until the server has answered, or a double click would undo itself.
- Reactions keep their places on the page while the numbers change, so that
  no other one moves below the finger.

### Who reacted

`WhoReacted` shows who gave a reaction, over the page beside it, and the page
`.../notes/<id>/reactions` lists all with their users
([decision](decisions/2026-12-30-who-reacted.md)).

- The popup opens once the pointer has rested on a reaction for 0.3 seconds, or
  the keyboard has reached it, and not by a touch: a click still adds or
  removes the reaction. The pointer can go into it. It is a popover, so it is
  above dialogs and not cut off in columns, and takes no focus.
- mikao asks the server then, and keeps the answer for half a minute, as long as
  the number stays the same. It asks again once a change of one's own reaction
  has ended, for the number shows that before the server knows.
- It has room for as many users as there will be before they come. It names 10.
  How many more there are goes by the number only if the server has another part
  of the list: it can count users whom it does not name, such as muted ones on
  some servers.
- The page can be reached without the pointer, from the menu of a note and from
  the page of the note. It loads its list again when the account changes its own
  reaction. For a renote without a text it is about the original.
- Of a note that the account may not see, the page names nobody. Older servers
  would tell.

### Overlays

The picker for emoji, replies and quotes lie over the page and move nothing in
it. `Overlay` in `web/src/notes` is a modal `<dialog>`, like the questions
before an action. So the browser keeps the focus in it and returns it, shows
it above everything, and closes the topmost one with the escape key.

- A click beside it closes it, but not if the pointer went down inside, as
  when text is selected.
- Small screens have it as a sheet at the bottom, which stands on the keyboard
  (`visualViewport`). On others, the picker is beside its button. The place
  is set by the script, as only that knows it.
- It is in the page where it was opened, so it gets the account from there.
- Closing a reply keeps the draft and says so. While the reply is being sent,
  it does not close. It asks first if that would stop an upload, or if the
  browser could not keep the draft.

### Writing notes

`Composer` in `web/src/notes` writes notes, on a page of its own and, for
replies and quotes, in an overlay with the other note. Its data comes from `ReadComposer`,
which reads the other note again. Its heading and its button name the
account that posts, and it says to whom a reply goes. It offers only the
visibilities that the service allows, and begins with the widest of them, or
with what the account has set on its server if that is narrower.

With an account on a Mastodon server, by its `can`:

- It lists to whom a private mention goes. Each name can be removed. It says
  that the author of a quoted post can read the quote, and that the author of
  the other post is not told of a reply that does not name them.
- It counts as the server does (`length.ts`), with the names that mikao will
  write in front of a private mention.
- It shows the language of the post, has one mark for all files, and offers for
  polls only the ends that the server allows.
- With files, it says until when the post can be scheduled. It names those of an
  old draft that the server must have deleted by now.

Each request that makes a note has the `key` of its draft
([section 5](05-misskey-access.md)).

What the composer does depends on the answer:

- It was refused: the draft stays and can be sent again.
- No answer came, or the note is still being sent: the draft says so, and
  can be sent again with the same key, also after a reload. For this, it is
  stored as sent before the request goes out.
- Nobody knows whether it was posted, or the key was used for another
  text: there is no button to post any more. The composer says how to
  look. The reader then discards the draft or makes it a new note.

The composer also schedules notes, and changes scheduled ones. Then it has a
time (`TimeField`), which `web/src/scheduled/time.ts` reads by the clocks of
the browser: `Date` alone takes some time without a word if the one that was
written does not exist or comes twice. The names of files and recipients go
with the post, so that the composer can show them later.

- If the draft was scheduled before with another text or time, the composer
  leads to the scheduled posts.
- The changes of a scheduled post are a draft of their own, for the version
  that was changed.
- Every operation on a scheduled post names the version that the page
  shows. If the scheduler or another tab was faster, the page says so and
  loads what is there now.
- The page of the scheduled posts loads itself again when one is due.

Before the page changes, the reader is asked if there is unsent text or an
upload is running (`useUnsent`). Going back does not ask, as the draft is
kept.

Renoting, voting and deleting ask in a dialog that names the account.
Reactions show at once and are undone if they fail; so should whatever
else can be repeated without harm.

### Posting with several accounts

`web/src/crosspost/` lets a composer post a new note with other accounts too.
The composer is still that of the account of its page, which always posts, and
has a slot for each part. `useCrossPost` has the state:

- All other accounts are in one list to choose from, each with its photo and
  color. Those that will post have details, closed at first. `signsOf` says what
  there is to know of each: a closed row shows the most serious sign, and the
  closed list how many accounts have one
  ([decision](decisions/2026-12-30-signs-of-accounts.md)). The button says how
  many post. The accounts come from `useAccounts`, so it works wherever a
  composer does.
- An account that cannot post, because it is disabled or needs another key or
  approval, keeps all from posting until the reader leaves it out.
- A moment after the last change, the service is asked what does not fit which
  account (`crossposts/check`).
- The files go to the other accounts when the draft is sent, one after the other
  ([decision](decisions/2026-12-29-cross-post-files.md)).
- The choice is in `accountStorage` beside the draft, with the outcome of each
  account. It is written down before the request goes out. All accounts use the
  key of the draft, as mikao tells the keys of accounts apart. So even if the
  choice is lost, nobody posts twice.
- After an answer got lost, or in a tab that is opened anew, the page looks up
  what became of each (`crossposts/outcomes`). It never sends anything by
  itself. The button sends only what surely was not posted. Of one that is
  unknown the reader has to say what they have found; only then it gets a new key.

A saved choice ticks its accounts, and says if some were removed since. What is
sent are always the accounts that are shown.

The page of the scheduled posts shows which others belong to one, and changes or
cancels them together. For changing all, the page of one has `?all`.

### Names in replies

A reply begins with the names of the author and of those whom the other note
names (`namesFor`), up to 20 besides the author. They are text and count as it
stands ([decision](decisions/2026-12-30-names-in-the-text.md)).

- `Draft.names` has what mikao wrote. A text of nothing but these is empty: it
  is not kept, not sent, and nobody is asked about it.
- A direct note has the list of `Recipients` besides, which decides. `Named`
  tells of names in the text that are not on it.
- Without a host, a name in a note means a user of its author's server. The
  names in a reply have the host of every user who is not on the account's
  server.

### Suggestions of users

While somebody types a name after "@", `useSuggestions` offers users: first those
whom the page knows, as the author of the other note, and then those whom the
account's server finds ([reference](../api/writing.md#get-apiv1accountsaccountsuggestions)).

- It asks after a pause of 0.2 seconds, and keeps the answers for a minute. Only
  the last question counts, and a failure shows nothing. No other server is
  asked. Misskey does not find users who have never done anything.
- An address of e-mail or a path of a URL is no name (`nameAt`). While
  characters are composed, as in Japanese, the keys belong to that.
- The enter and tab keys write the marked name, unless it stands there already.
  Then the line ends, as it would without the list.
- The list is a popover beside the line (`caretOf`). So it is above a dialog that
  the field is in, and inside what a keyboard leaves of the screen. The escape
  key closes the list and not the dialog. The focus stays in the field.
- If a post goes to several servers, names are written with their host, those of
  the account's own server too.

### Drafts

A draft is in `accountStorage`, one for each account and occasion: a new
note, a reply to a certain note, a quote of one, the changes of a scheduled
post.

All that is kept for accounts is deleted

- at the logout, which asks first if there is anything,
- when a page, an answer or the stream says that nobody is logged in,
  wherever the session has ended, and
- when somebody else is logged in.

The page for a failure of mikao does not count, as mikao may not have found
out who it is. `noticeReader` in `web/src/accounts.ts` does this for every
view. It writes down the name of the reader, and a tab stores nothing once
that is gone or another one: a composer that is still open would otherwise
bring its draft back. The text stays in the open page, so that its author
can copy it.

### Uploads

A file is sent as the body of a request, and nothing else is in it
([decision](decisions/2026-12-28-uploads.md)). The
[reference](../api/uploads.md) has the headers and limits. The operation is
registered with `upload` of `accounts`, so it belongs to an account like
every other. The limits of the JSON API do not apply: each read has a
deadline of its own, and the size is limited as in
[section 5](05-misskey-access.md).

The composer sends the description and the sensitive mark right before the
note. It uploads one file after another with `sendFile`, which tells how
far it is. Leaving the page cancels what is on its way.

`useAttachments` in `web/src/notes/` puts together what the draft, the uploads
and the browser know of a file. A key names it, which stays the same from the
moment it is chosen, also when a cropped photo takes its place. Photos show at
once: `readPicture` draws the file itself, small, on a canvas, as the policy
allows no other way. After a reload there is what the server has, and what nobody
can show is a sign with its name. The dialog for one file writes everything into
the draft at once, so it can be closed in any way.

Photos are cropped in the browser
([decision](decisions/2026-12-30-cropping-in-the-browser.md)). `cropping` in a
draft says that its file is still the whole photo: whatever sends a draft must
refuse it then. `stillOf` knows from the bytes what can be cropped. The new file
is of the same kind if the browser can write that, and otherwise JPEG, or PNG if
a part of it is transparent. Each crop is made of the whole photo.

A reverse proxy must allow bodies as large as the files, and should pass
them on without storing them first: otherwise the progress is that of the
way to the proxy. Caddy does both by default, and the example for nginx
says so.

### Choosing emoji

`EmojiPicker` offers the last 30 that were used, those of the account's server
and common ones. A list can have thousands and take megabytes, so the browser
asks for it when the picker is opened for the first time, and keeps it as long
as the document. Only the rows on the screen are in the page.

- Categories are closed at first, and a "/" in their names makes folders, as in
  Misskey. Those that were opened stay open as long as the document.
- A search looks through all. The enter key takes the first one found.
- Without any used ones, there are a few usual ones. Those that the server has
  removed are left out.
- On screens for fingers the search does not take the focus, or the keyboard
  would cover the emoji.
- For a text, the picker stays open, so that several can be chosen.

The view of every page also says who is logged in, as `user`, or `null`,
and which parts of the administration they may use. The header shows it. It comes with each navigation, so the header is
right even if the session has ended in the meantime.

### Users

`web/src/users/` has the components for users.

- Operations on a user take the id, not the name: the change then applies
  to whom the page shows, and needs no call to find them.
- What following led to is in the answer, and the page shows it in place.
  If the outcome is unknown, or could not be read, the page is loaded
  again.
- Unfollowing and rejecting a request ask first.
- One's own profile tells of requests to follow only while there are some. It
  leads to itself as each of the reader's other accounts sees it, where that one
  can follow it. Whether one does already would cost a call for each.
- mikao does not edit one's own profile. The page links to Misskey's.
- A list that the user hides says so, in place of the list.
- Users who were answered stay on the page of requests until it is loaded
  again, so that no button moves below the pointer.

### Notifications

`/a/<account>/notifications` shows a sentence for each notification, or
for several that were grouped, and the note it is about as a `NoteItem`.
`sentences` in `web/src/notifications/NotificationItem.tsx` has one for
each type, and the type check fails if one is missing. Follow requests
link to `/a/<account>/follow-requests`.

Loading them marks nothing as read. The script sends
`POST .../notifications/read` with the newest one it shows, as `seen`,
once the reader has seen it. That is so when all of this holds:

- The page shows the newest part, and mikao knows of unread ones or does
  not know the number.
- The top of the list has been on the screen for one second without a
  break, in a tab that shows. `whenSeen` waits for that. A tab in the
  background waits until the reader comes to it, and so does a page that
  the browser loads in advance.
- The page is as mikao has just told it. One that comes from the memory of the
  document shows at once, but marks nothing and tells no number until it was
  asked for again. If that fails, it has a button "Mark as read" instead.
- New ones that were added above what one reads thus wait until one goes up.
  Whoever has left the page at its top sees them there.

If there are newer ones by then, the answer has them. The page adds them
above, and they have to be seen in the same way before it asks again. If
marking fails, the page says why and offers the button. It does not try
again by itself.

On the pages of a Mastodon account, a line above the list says how many the server
holds back, and links to its page for them. The ids of notifications are compared
with `isAfter` in `web/src/notifications/list.ts`, as those of Mastodon get
longer.

The numbers of unread ones are no part of a view, since it would have to
wait for the servers of all accounts. `useUnreadCounts` in
`web/src/unread.tsx` asks `GET /api/v1/me/unread-notifications` when a
document has been loaded, and once a minute while its tab shows. It is
one request for all accounts, as slow ones could otherwise take all
connections of the browser to mikao. Each also counts as use of the
session, so one does not end for lack of use (section 3) while a tab
shows; its longest time stays. The navigation shows the number of the account, the switcher
those of the others. While somebody waits for an answer
to a follow request, which the same request tells, the navigation has a
link "Follow requests". A page that knows better calls `report`, and so
does the stream. What was asked for before something else was told does not
count. The answer for all accounts can be 50 seconds old, so for an
account without a stream it does not replace what a page has told since. As
long as the stream tells the numbers of the account whose page is shown, they
are not asked for.

### Live updates

An open page of an account has a WebSocket to mikao, through which it hears
what happens there ([section 5](05-misskey-access.md)). Without one, pages
work as if there were none.

- `Stream` in `web/src/live/stream.ts` holds it for the document. It goes on
  when the reader goes to another page of the account, and another account
  gets another one.
- The page says which timelines it shows and which notes, with `follow` and
  `watch`. `NoteItem` does the latter, so changes and deletions show on
  every page that uses it.
- The address has the id of the connection that the page shows. mikao
  refuses it if that is not the one of the URL, as somebody else may have
  logged in since.
- A browser does not tell scripts why a WebSocket was refused. So mikao
  accepts it and then closes it, with a code that says what to do. The
  [reference](../api/stream.md) has the codes and messages. If the session
  has ended for good, the browser deletes what is kept for accounts.
- It comes back after a random time between 1.5 and 3 seconds, which
  doubles each time up to 2 minutes, so that a restart of mikao does not
  bring all at once.
- A tab that has been in the background for a minute closes its stream, and
  opens another one when it shows again
  ([decision](decisions/2026-12-28-background-tabs.md)).
- Regular pings and messages tell both sides that the other one is there,
  and keep proxies from closing the connection.

`useNewest` in `web/src/live/useNewest.ts` adds to a list what is new. When
the stream becomes live, also for the first time, it first asks for what
follows the newest entry of the list, and keeps what arrives meanwhile. So
there is no gap, and nothing shows twice.

- After three parts it gives up. The page then says that there are more new
  ones, and adds none until the reader asks for them.
- Whoever is at the top sees what is new at once, and stays at the top. If there
  is more than the list adds by itself, it is loaded anew (`useFollowTop`).
- Further down, what one reads stays where it is (`useStill`). A button at the top
  of the screen tells how many new ones are above, and leads there. Whoever goes
  to the top right before a change shows stays there.
- At the top, too, everything stays in its place while a dialog is open, as for
  a reply, or a video plays.
- A list of notes holds 200. If one would have to go that is on the screen
  or above, no more are added, as after too large a gap. So it is with more
  than 200 notifications.
- Without a stream, as while it is down, the list asks
  for new ones once a minute as long as its tab shows. So do the notes of a
  profile, which no stream tells of.
- Only where new notes do not come by themselves is there a button to ask for
  them: on other parts than the newest, after a gap, and if looking for them has
  failed.
- A late note from another server takes its place among the others.
- Only the newest part of a timeline and of notifications gets new ones.
- Threads get changes of their notes, but new replies only when one goes there
  again or asks for them.
- The reader's own reactions and votes show at once. For two seconds after
  one, what the stream says of the note is ignored, as it may be older.

### Changing something

The script sends all changes to the JSON API, and `send` in
`web/src/api.ts` does that. Register the operation in `internal/web`
with the `handle` of the API, which passes on the user as for pages, and
read the body with `decode`, but for files. The service decides what is
allowed. A successful change without a result answers 204.

Describe the operation in [the reference](../api/README.md), which has all
that clients need to know: requests, limits, answers and errors. A test
fails until it is there.

`apiErrors` in `internal/web/api.go` maps all errors, those of the
service included, to a status, a code and a sentence to show to the reader.
Whatever it lacks becomes a 500 without details and is logged. The status
401 always means that there is no session, never a wrong password. The
script then loads the document, which leads to the login.

What a Misskey server answers is untrusted, so the message is mikao's own
for each kind of error of `internal/misskey` and `internal/netguard`. The
error itself goes to the log. If the server failed or cannot be reached,
the status is 503. It would be 502 by the letter, but Cloudflare replaces
answers with 502 and 504 by a page of its own.

In components, `Form` and `ActionButton` show the messages and do these
steps. Their buttons are disabled until the script runs. A browser that
sent a login form by itself would put the password into the URL. Forms
thus need the script, but not the renderer. After a login or logout the
browser loads a document, so that nothing private stays in memory.

### Logins and secrets

If the user has a second login step, the first request to log in is refused,
and the same one is sent again with a code
([reference](../api/me.md#post-apiv1login)).

What is shown only once, such as a password that mikao made up, the secret
for an app or recovery codes, is in the answer of an operation and never in
the data of a page. The component keeps it with `useSecret`, which forgets
it when the reader leaves.

`QrCode` draws a QR code as SVG in the page. The package `qr` makes it in
the browser, so no other service sees the text, and the content security
policy needs no exception, as it would for a picture in a `data:` URL.

### Administration

Pages offer only what their reader may do. The loader asks the service,
with `AdministrationBy` and `ActionsOn`, and puts the answer into the
page's data, so neither handlers nor components know the role matrix.
The operations decide again when they are called.

- `adminSections` in `internal/web/admin.go` lists the parts of the
  administration and to whom each is offered. A line there adds a part
  to the navigation and, if it is somebody's first, to the header.
- `adminPage` wraps the loader of each page. Somebody who administers
  nothing gets "not found".
- `AdministrationNavigation` in `web/src/frame/` leads to its parts.
- Whatever ends sessions or cannot be undone uses `ConfirmButton`, which
  asks in a modal dialog.
- Deleting a user answers with the accounts whose access token could not be
  revoked. The page then shows them, as their user has to do it.
- What administrators do to themselves may end their session: changing
  their role, disabling and deleting. The dialog says so, and afterward
  the browser loads the front page. The page doesn't say in advance that
  somebody is the last superadmin; the dialog shows the refusal.
- A password made up by mikao is only in the answer to the request and
  in the state of the component that shows it (`useSecret`), never in a
  view, which the renderer would see, or in a URL.

### System settings

The page shows whatever settings the service defines, each in a form of
its own. A change names the value the page showed. If that is outdated,
the answer is 409 `setting_changed`, and the form shows the current value
beside what was typed; saving again replaces it.

### Administrators and connections

`/admin/connections` shows to whom a connection belongs, its account and
its state. It leaves out the name and picture of the account and what its
key allows, as they are not needed to manage it. One's own connections
are only listed there; one manages them as their owner.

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
  start of a long text is parsed until the reader asks for more. A page
  has 30 notes of a list, or up to 46 of a thread. A text
  beyond Misskey's own limit shows without its markup.
- Whatever markup moves or enlarges is clipped to the box of its text.
  Animations need the reader not to prefer reduced motion, and are never
  fast enough to flash.
- Texts of Mastodon servers are HTML. Go parses it and keeps a tree of known
  elements (`internal/richtext`), which `Content` in `web/src/notes` renders.
  Of other elements only the text stays, and of scripts and the like nothing.
  No attribute gets through but the address of a link. Mentions and hashtags
  are what the server lists as such, never what a class says. At most 50 kB
  are read, into 1500 nodes and 16 levels; a longer text says that it goes on.
  The tree nests as HTML allows, or a browser would read the document in
  another way than React.
- Names, content warnings and choices of polls of these servers are plain
  text with custom emoji. Misskey's markup means nothing there.
- Links open only for `http` and `https`. A link with a label also shows
  its host, whatever the label is, and an address shows as the browser
  understands it, with look-alike letters as `xn--`. Inside effects that
  move or hide things, links are text, as these could part a label from
  its host.
- What a content warning hides and sensitive files are not in the page
  until the reader asks, so nothing of them loads. The viewer covers
  sensitive files, too, until the reader uncovers them there or in the page.
- A file of which the account's server has no copy is only a link. The viewer
  leaves it out, so that nothing loads from a third server by itself.
- A strict content security policy allows scripts from mikao only.
  Documents contain no script of their own, so it needs no nonce. The
  embedded view is data the browser doesn't run, escaped so that no text
  in it can end its element.
- In profiles, the description and the values of fields are treated like
  notes, and so are their links. 16 fields show at first.
- Images and videos load directly from their servers without a referrer.
  Those servers thus see the reader's address, as with Misskey's own
  client when it loads from another server. Proxying would hide it but
  make mikao carry all media. The pictures of one's own accounts load in
  the same way. The policy allows `https` only, and the
  hosts in `MIKAO_DEV_MISSKEY_HOSTS`. Without its image, a custom emoji
  shows as its name.
- An image shows by the preview that the server has made. If there is none or
  it does not load, as of kinds that the server cannot read, the original
  shows. GIF and APNG images of up to 10 MB always do, since previews do not
  move, except for readers who want no motion.

The frontend of Misskey is licensed under the AGPL. No code is copied
from it. `misskey-js` and `mfm-js` are separate MIT-licensed libraries.
