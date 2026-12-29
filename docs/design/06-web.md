# 6. Web interface

## URLs

| URL                              | Page                                  |
|----------------------------------|---------------------------------------|
| `/`                              | public front page, or one's accounts  |
| `/login`                         | login                                 |
| `/a/<user>@<host>/home`          | home timeline; `local`, `social` and `global` likewise. `?until=<id>` and `?since=<id>` show the notes before and after one |
| `/a/<user>@<host>/notifications` | notifications                         |
| `/a/<user>@<host>/notes/<id>`    | a note and its thread; `?after=<id>` goes on with the replies |
| `/a/<user>@<host>/compose`       | writing a note; `?reply=<id>` and `?quote=<id>` for one about another |
| `/a/<user>@<host>/users/<acct>`  | a profile with the user's notes; `.../with-replies`, `.../followers` and `.../following` |
| `/a/<user>@<host>/follow-requests` | who asks to follow the account      |
| `/a/<user>@<host>/scheduled`     | scheduled posts; `.../<id>` for changing one |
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
| `/api/v1/me/...`                 | JSON API for one's own user           |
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
   that loads the data. It gets the user who is logged in; others are
   sent to `/login?next=<path>` and come back afterwards. It returns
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
  of the account wrong, so a new one needs an entry only if it changes less. An
  answer that was asked for before a change does not count, and is asked for again.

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
no class can name, such as a colour from a note, go through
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
wrong account, so it has the colour of the account whose page it is, and
always shows the address, for colours repeat
([decision](decisions/2026-12-29-colours-of-accounts.md)). So do the composer
and the questions before an action, with `Acting`. Pages of no account have no
colour.

There is one of everything in it, since the server does not know the size of
the screen, and `frame.css` arranges it:

| Width         | Account         | Navigation     | Other accounts   |
|---------------|-----------------|----------------|------------------|
| up to 699 px  | bar at the top  | at the bottom  | in a sheet       |
| 700 to 1079   | bar at the top  | at the side    | in a sheet       |
| from 1080 on  | at the side     | at the side    | always beside it |

The view of every page also has the reader's `accounts`, up to 200, for the
switcher. It consists of plain links to the home page of each account, which
can be opened in tabs. The switcher and the menu are `Popover`s, which open
without the script.

The document scrolls, and no element inside it does instead: going back, new
notes above and marking notifications as read go by what is on the screen.

### Looks

- `web/src/style.css` has the colours as variables, those of accounts as the
  classes `hue-0` to `hue-7`, and what all pages share, such as buttons, tabs,
  notices and tables. Style sheets use the variables and no colours.
- Icons are those of Lucide, as components. They are for the eye only: every
  button has its words, which may be hidden where there is no room for them.
  An icon takes up to 500 bytes of a page, so nothing that a page can have
  hundreds of gets one.
- Buttons are at least 44 pixels high. `main-button` is for what a page or a
  form is for, `bad-button` for what takes something away for good.
- `Table` shows its rows as lists on small screens.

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

Mentions lead to profiles in mikao. Hashtags lead to their page on the
account's server, since mikao has no search.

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

### Writing notes

`Composer` in `web/src/notes` writes notes, on a page of its own and, for
replies and quotes, below the note. Its data comes from `ReadComposer`,
which reads the other note again. Its heading and its button name the
account that posts, and it says to whom a reply goes. It offers only the
visibilities that the service allows, and begins with the widest of them.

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

A reverse proxy must allow bodies as large as the files, and should pass
them on without storing them first: otherwise the progress is that of the
way to the proxy. Caddy does both by default, and the example for nginx
says so.

### Choosing emoji

`EmojiPicker` offers common emoji and those of the account's server. A list
can have thousands and take megabytes, so the browser asks for it when the
picker is opened for the first time, and keeps it as long as the document.
Only the rows on the screen are in the page.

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
- What one reads stays where it is (`useStill`). A button at the top of the
  screen tells how many new ones are above, and leads there.
- A list of notes holds 200. If one would have to go that is on the screen
  or above, no more are added, as after too large a gap. So it is with more
  than 200 notifications.
- Without a stream, as for Mastodon accounts or while it is down, the list asks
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
  their role, disabling and deleting. The dialog says so, and afterwards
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
  until the reader asks, so nothing of them loads.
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

The frontend of Misskey is licensed under the AGPL. No code is copied
from it. `misskey-js` and `mfm-js` are separate MIT-licensed libraries.
