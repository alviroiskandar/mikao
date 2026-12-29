# 5. Misskey access

## Calls

- Keys travel in the `Authorization` header, never in a URL. That holds
  for the WebSocket too.
- A read is repeated once if the connection or a gateway failed. A write
  is never repeated: `notes/create` has no idempotency key, so a retry
  after a timeout could post twice.
- The outcome of a write is known if no connection was made, if Misskey
  confirmed it, or if it was refused with a status from 400 to 499 except
  408. Anything else is reported to the user as unknown: a lost or broken
  answer, a redirect, and every status from 500 on. That includes
  Misskey's own internal errors, since it can fail after it has made a
  note. The code `INTERNAL_ERROR` counts as one with any status. An upload cut short stores nothing.
- What makes a note is asked for with a key, so that it is not posted
  twice (below).
- Collecting the key of a MiAuth session counts as a write, as Misskey
  gives it out only once.
- Only Misskey's own error codes say that a key is refused or lacks a
  permission. A proxy in front of the server may send the same status for
  other reasons.
- An answer may have 1 MiB, or 8 MiB if it is a list. In a sample of
  eight public servers the largest list of emoji had 3.8 MB, for 14700 of
  them, and the largest server details 8 kB.
- At most 16 calls run at once for a user, whatever they are for:
  connecting and checking accounts, MiAuth, timelines, writing. Further
  ones wait, and fail as "busy" if the request ends first. This bounds
  the memory that the answers of a user's own servers can take, also for
  reads that go on when nobody waits for them. Three things are apart:
  server details and emoji have limits of their own (below); uploads can
  take long, so they would hold up everything else; and access tokens
  must be revoked whatever else goes on. The last two have short answers.
- There is no such limit for all users together, as only administrators
  create users.
- Elements of a list that cannot be understood are left out, and paging
  continues after them.
- Misskey counts most limits per account and endpoint, across all of an
  account's clients. A refused call counts as well. After a 429 mikao
  shows the user when the action is possible again.
- Some servers limit every endpoint, such as `notes/show` to two calls a
  second, which one meets by reading two threads. So a read waits if
  `Retry-After` is two seconds at most, up to twice, and only if the time of
  whoever asked is enough. At most 8 reads of a connection wait at once; a
  further one fails, which keeps them from piling up. What changes something
  never waits: whoever wants it done should know when it is.
- Notifications are read with `markAsRead` false. They are marked as
  read only when the user has seen them (below).

### What a server can do

`remoteServer` in `internal/service/server.go` is what an account's server
can do. `activeAccount` holds one, and the operations reach the server in no
other way, nor do they ask what software it runs
([decision](decisions/2026-12-29-mastodon-structure.md)). `misskeyServer` is
the client of `internal/misskey` with some methods of its own, and
`mastodonServer` is the one for Mastodon ([below](#mastodon-servers)).

- `Thread` and `Replies` read a thread. How many calls that takes, and how
  much of the thread they return, depends on the server.
- `Limits` says what a note may have. Misskey tells the length of a text and
  the size of a file; the rest are constants. The composer gets them all.
  `Connection.CheckPost` knows what holds for all servers of a kind, as it runs
  before one is asked, and `newNote` checks a note against `Limits`.
- `LocalNotes` says whether the server can keep a note to itself.
- `MarkNotificationsRead`, `Waiting` and `HeldBack` are about notifications,
  which servers mark, count and hold back in different ways.
- `Searchability` says who finds the next note by searching, for servers that
  want to know.
- The timelines and `UserNotes` answer what follows a note with the same notes
  that the newest part of the list has. How they do that is up to them.
- `SendsEmojis` says whether notes and users come with the URLs of all their
  emoji.

What comes from a `remoteServer` still has to go through `complete` or a
`completion`.

What mikao can do with an account is in `Abilities`
(`internal/service/abilities.go`), which pages and commands go by. `beginUse`,
which every use of a connection passes, refuses what is not possible with
`ErrNotSupported`, before anything is recorded or asked. It also refuses what
the token of a connection is known not to allow
([section 4](04-misskey-accounts.md#when-mikao-comes-to-need-more)). An action that is not
listed there as one that reads, follows or is about notifications counts as
writing. Operations that prepare writing but are recorded as reading, and
those that open a stream, look at `Abilities` themselves.

Only accounts that exist are reached like this. What a new server is and has
(`new_server.go`), MiAuth, and what is kept of a server for all accounts
still speak with Misskey directly.

The words of the interface are Misskey's. The client for Mastodon answers in
them:

| Misskey's                       | From Mastodon                          |
|---------------------------------|----------------------------------------|
| `public`, `home`, `followers`, `specified` | `public`, `unlisted`, `private`, `direct`. Who gets a direct note is in its text there |
| a reaction, and `likeOnly`      | a favourite is a heart, and all notes accept only that |
| the notification of a renote, with the renote | is about the original. The client puts that into a renote of its own |
| types of notifications          | the same where they mean the same. Others are in `ExtraNotificationTypes`, and `NotificationExtra` says what they are about |
| a reply without the note it replies to | is not deleted; Mastodon never sends that note. `NoteExtra.LeftOut` says so |
| `Paging.SinceID`                | `min_id`, but the order must be turned round, as Misskey begins with the oldest |
| `misskey.Error` with its kind   | the same kinds, with the client's own error in the chain. `ErrTokenRefused` is `ErrKeyRefused`, or connections would not become invalid. `ErrNotMastodon` is `ErrNotMisskey` |
| codes such as `ALREADY_FOLLOWING`, which mean that nothing had to change | no error, as Mastodon repeats such calls without one |
| codes with a meaning of their own, such as `LTL_DISABLED` or `NO_FOLLOW_REQUEST` | the client sets the code where it can tell, by the details of the server or the status |
| permissions                     | those that the scopes stand for, so that pages can explain what is missing. The server names the scopes only once, with the token, so `CheckPermissions` answers from what is stored |
| `Emojis` of a note or user of the account's server, which `completion` fills in | come with each post and account; `completion` must not replace them |
| `localOnly`                     | does not exist, so `LocalNotes` answers `LocalNotesLeave` |
| `searchableBy`                  | does not exist, so `Searchability` answers nothing |
| the channels of a stream        | `main` and `homeTimeline` are both `user`, `localTimeline` is `public:local`, and `globalTimeline` is `public` |
| `StreamConnected`               | Mastodon confirms nothing; `mastodonStream` makes it up after a moment without an error |
| `StreamRefused`                 | an error of the endpoint `streaming` with the status 401 |

## Notes

`internal/service/notes.go` reads lists of notes in both directions. A
request names a note and asks for those before it, or for those directly
after it. Any list that Misskey pages by the ids of notes can use it.

- A page can have fewer notes than asked for without being the last one.
  A list has ended when Misskey answers nothing. On misskey.io, people can
  choose the languages of the notes that they see. The server leaves the
  others out afterwards, so a list seems to end where a whole page has none.
- What follows a note in a timeline is searched in its 100 newest notes.
  Misskey's own answer comes from its database, where it leaves out
  replies that the newest part shows: one's own to others in the home
  timeline, and those to oneself in the local one. An administrator can
  also turn that answer off.
- If the 100 newest do not reach back to the note, mikao takes Misskey's
  answer. Such replies are missing then, and without an answer the notes
  between are.
- The local, social and global timelines can be turned off, by the server
  or by a role of the account. This is an error of its own.

Notes leave the service as Misskey sends them, completed with what only
the account's server knows: the URLs of its own emoji and notes. Whatever
reads notes passes them through `complete` or a `completion`. That looks
up all emoji of an answer at once, and refuses an answer that contains
the key.

`api.NewNote` is the one conversion to what pages and `--json` get. It is
in `internal/api` because both use the types of that package, and because
it needs nothing but the note. It sorts the reactions, leaves no list or
map null, hides what the account may not read, and tells notes that are
gone from those that were not loaded. Misskey sends details of a note, of
the original of a renote, and of that one's original. Only there does a
missing note mean that it was deleted.

On some servers, moderators can put a content warning on a user, on a
server or on a note. The author's own warning, `cw`, says nothing of it.
`Note.Warning` joins them, the author's first, so that it shows wherever the
note does. A mere renote has none, as the original has its own.

## Users

`internal/service/profiles.go` reads users, and `follows.go` changes whom
an account follows. `api.NewProfile` is the one conversion of a profile.

- A name has one spelling, `UserName`: without the host for users of the
  account's own server, the host in ASCII and lower case, and the username
  as its server writes it. `ParseUserName` accepts the others. Names of
  other servers can have dots and hyphens.
- Misskey sends 0 for a count that the user hides. mikao tells that from
  the visibility of the list, and shows it as hidden. Moderators of the
  server see all lists.
- The time of registration is that of the user's id. For users of other
  servers it is when the account's server first heard of them.
- A suspended user does not exist for anybody but moderators of the
  server, and neither does a remote user whom the server cannot find.
- Without replies means without those to others. Misskey leaves them out
  only among the newest notes, so mikao does it for the older ones.
- What follows a note is found as in timelines.
- If a user blocks the account, Misskey answers as if they had no notes.

### Following

- Misskey does not say whether following somebody made a follower or only
  a request: users who approve followers, users of other servers, and some
  others by their settings get a request. So the profile is read again
  after each change, and that is what is shown.
- If only this reading fails, the change is reported as made.
- To follow somebody whom the account follows already is no error, nor is
  ending what has ended. The caller gets the state as it is, or an error
  if it cannot be read.
- Misskey counts at most 100 calls an hour for following, and as many for
  unfollowing. Calls that change nothing count too.
- Asking again replaces the request and notifies the user again, so pages
  offer to cancel it instead.
- Misskey does not say so if there was no request to reject. mikao looks
  before.

## Notifications

`internal/service/notifications.go` reads, marks and counts them.
`api.NewNotification` is the one conversion to what pages and `--json`
get, and one `completion` looks up the emoji of a page.

- mikao reads `i/notifications` and groups reactions to one note, and
  renotes of one, that directly follow each other. Misskey's own
  grouped list has the same limit, but gives a group the id of its
  oldest member
  ([decision](decisions/2026-12-28-own-notification-groups.md)). A
  group ends where a page does.
- Misskey counts some that it does not show, such as follow requests
  that were answered. So a page can be short, and the number of unread
  ones higher than what one sees. If an answer is empty, mikao asks
  once more for 100. More hidden ones than that in a row end the list
  too early.
- 2026.9.0 and 2026.12.1 have the same types. Of one that mikao does
  not know, only the time and the name are used.

### Marking as read

Misskey marks all notifications as read, never a part of them. One that
arrives between loading and marking must not be lost, so whoever marks
names the newest one they have seen. mikao then

1. asks for what is newer, and marks nothing if there is anything,
2. marks all,
3. asks again, and returns what arrived since the first question.

What is returned after the mark may be read on Misskey, but it is
shown. If the last question fails, the answer says that they are marked
and that others may have arrived; the page and the command line tell
so. Thus a notification can only go unnoticed if it arrives between the
first two steps, which takes a fraction of a second, and the answer
gets lost, for example because the reader closes the tab at that
moment. It is still in the list then. Misskey also answers a little
before it has marked them; one that arrives in those milliseconds,
after the last question, is marked too.

### Counting unread ones

Misskey tells the number with the account itself, by `i`, which takes a
call for each account.

- No page asks for the numbers of other accounts. The notifications
  page asks for that of its own account, beside the list, and waits 2
  seconds for it. Without the number it takes some to be unread.
- `CountUnread` returns those of all accounts of a user that can be
  used. The browser calls it apart from pages (section 6). It waits 2
  seconds at most. What is not known then is `null`, and the call goes
  on for the next time.
- An account is asked at most every 50 seconds, by all tabs together. A
  failure is kept as long. Without Redis nothing is kept, and each open
  tab causes a call for each account once a minute.
- At most 4 accounts of a user are asked at once, for 10 seconds each,
  so slow servers leave room for the calls of pages. If a user has more
  slow accounts than that, the numbers of others can take a few minutes
  to appear.
- Marking as read drops the number.
- The same answer says whether somebody waits for an answer to a follow
  request. It is returned and kept with the number, at no further cost.
- While a page has a stream, that tells the numbers of its account, which
  are not asked for then: each WebSocket calls `i` when it opens and counts
  along. It asks again every 5 minutes, and when mikao has answered a follow
  request, since Misskey does not tell of everything.
  The other accounts of the user are asked as above.
- Misskey takes a call of `i` for a visit: it adds the day to the
  `loggedInDates` of the account. A tab of mikao that shows thus does
  so for all accounts of the user.

## Mastodon servers

`internal/service/mastodon_server.go` asks them, and `mastodon_notes.go` turns
what they say into mikao's types. What only they have is in `NoteExtra` and
`UserExtra` of `internal/misskey`, and in fields of JSON that are left out for
other servers. These types read nothing from JSON, since a Misskey server
could send anything under their names.

- **Texts** are HTML. `internal/richtext` makes a tree of them (section 6).
  `text` has the same as plain text, with the addresses of the links.
- **Visibilities** keep Misskey's names in JSON. Pages and commands call them as
  Mastodon does. One that mikao does not know counts as direct.
- **Quotes** show only if the server calls them `accepted`. Otherwise
  `quoteState` says why there is none, and nothing of the quoted post leaves
  the service, though some servers send it.
- **Filters** of the account are applied to each place
  ([decision](decisions/2026-12-29-mastodon-filters.md)).
- **Files**: Mastodon tells whether something is a picture, a video or sound,
  but not its type or size. One of which the account's server has no copy is
  only a link, so that nothing loads from a third server by itself.
- **Replies**: the posts that they reply to take another call
  ([decision](decisions/2026-12-29-mastodon-replies.md)).
- **Threads** come as a whole. mikao sorts them by ids and shows as much at once
  as of other threads; more replies take the same call again. A reply to a post
  that the account cannot see stands below the first post. If a thread has more
  than 8 MiB, there is only the post, and the page says so.
- **Names** of users are those in `acct`, with the host as mikao writes hosts. A
  post whose author has no proper name is left out. A host that is that of the
  account's server means one of its own users.
- **Notifications** come by the first version of the API, with one more call for
  the posts to which replies belong, and mikao groups them as those of Misskey.
  Each has a sentence, also if its post is gone, if its author has no proper name,
  or if a filter hides the post: it counts as unread, so somebody has to be able
  to see it. A hidden post keeps only the line that names the filter. Of a type
  that mikao does not know, the server is asked for a title in its own words.
  Their ids are numbers that get longer, unlike those of Misskey.
- **Held back**: Mastodon keeps notifications apart if the settings of the
  account say so, by default private mentions by users whom it does not follow.
  They are in no list and not counted. The first page and the command line say
  how many there are, and link to the page of the server that shows them.
  Mastodon tells that only of mentions and quotes. If the settings hold back
  users whom the account does not follow, who do not follow it, new ones or bots,
  follows and favourites by them are missing too, and mikao says that there may be
  some. It does not say so of users whom moderators have limited: that is the
  default, and everybody would read it all the time. Once its user lets them through, they stand in the list where
  they belong by their time, below what was read before.
- **Marking as read** moves the marker that all programs of the account share
  ([decision](decisions/2026-12-29-mastodon-marker.md)). Newer notifications stay
  unread, so mikao need not look again afterwards.
- **Following** is what the server says when it is asked afterwards. The answer to
  a follow itself claims that users of other servers are followed, though
  theirs have not confirmed it. Mastodon refuses in words only, so mikao then
  asks how the two stand, and whether the user has moved. If neither says why,
  and the status is 422, the account most likely follows as many as it may.
- **Withdrawing a request** is the same operation as unfollowing. So mikao first
  looks whether there still is a request, or it would end what was accepted
  meanwhile. Between these two calls that can still happen.
- **Lists of followers** by cursors that are no ids. A list that the user
  hides looks empty, so mikao looks at the user if it is.

Normal, and explained where one meets it:

- A server can turn its public timelines off, for all or for some roles. It then
  answers with nothing. If the first part is empty, mikao looks into the details
  of the server to tell.
- A home timeline has a few hundred posts at most. For an account that was not
  used for long, the server makes it anew, and says with the status 206 that it
  is not finished.
- There is no social timeline.

A token has 300 calls in 5 minutes, and an account 300 in 15 minutes that name
a place in a list, with all its programs together. A limit is waited for as with
Misskey, if it is a matter of two seconds; otherwise the reader is told when to
come back. An account can begin to follow 400 users a day. With more, it is told
to come back after midnight, UTC.

While a page is open, mikao asks once a minute for what
[the stream does not tell](#streams-of-mastodon-servers). For all pages, columns
and tabs of a connection together, that is

- 2 calls for the numbers: `unread_count`, which counts up to 100, and
  `verify_credentials` for the follow requests;
- 1 for each 20 posts that show, and 5 at most.

So one timeline takes some 25 of the 300 calls in 5 minutes, and never more than
35. A new post that replies to another one or quotes takes one more, up to 20 in a
minute. The notes of a user are not in the stream: such a page asks once a minute
what is new.

If the server has no stream that works, a page or column that shows a timeline or
notifications asks once a minute too. That takes one call, and another one if there
are replies, and for each of them 15 of the 300 in 15 minutes that name a place in a
list.

### Writing with Mastodon accounts

`mastodon_writes.go` does it. Posting once and who sees a post hold as below;
this is what is different:

- **Names.** Only those whom the text names are told of a post, so `Prepare`
  writes the names of recipients that it lacks in front of it
  ([decision](decisions/2026-12-29-names-and-defaults.md)). The composer has them in
  the text already ([decision](decisions/2026-12-30-names-in-the-text.md)). `ReadComposer` gives
  the author of the other post and up to 20 whom it names. A private mention
  whose text names somebody else is refused.
- **Settings of the account** for new posts are read with the composer. The
  visibility, the language and whether files are sensitive are sent with every
  post. Who may quote it is not, so there the setting counts.
- **Quotes** need the leave of the author, which `quote_approval` of a post
  tells; `Note.quotable` has it. The author is told of a quote and can read it,
  also if it is for followers only. A private mention that quotes has to go to
  that author.
- **Files** have to be processed before a post can have them. An upload waits up
  to a minute for that and a post up to 10 seconds; then nothing is posted,
  and a scheduled post is tried again. The server deletes a file after a day if
  no post has it
  ([decision](decisions/2026-12-29-files-of-scheduled-posts.md)). They are
  sensitive or not all together.
- **Counting** follows the server: what looks like one character is one, an
  address has a fixed length, a name counts without its host, and the
  content warning counts too. `internal/mastodon/length.go` and
  `web/src/notes/length.ts` do the same and share their samples. For rare
  addresses the releases differ, and the server has the last word.
- **Favourites** are the only reaction, and an account has one boost of a post. A
  boost can be taken back by the id of the post, for `renoted` does not say
  which boost it is.
- **Votes** are cast once, for all choices together, and not in one's own polls.
- **The answer** to a favourite, or to taking it or a boost back, is shown as
  it is. The server may show the old state for a moment if it is asked again.
- **Refusals** come in the language of the account. If a post is refused, mikao
  goes by `unexpected_accounts` and by whether the files still exist.
- **`Idempotency-Key`** is sent as a second line of defence. The server remembers
  it for an hour, but only once the post is made, so the table `submissions`
  decides. The client writes the header in small letters: with the usual
  spelling, Go repeats a request by itself if the connection breaks.

## What a look costs

| What                                  | Calls to the server           |
|---------------------------------------|-------------------------------|
| a page of a timeline                  | 1                             |
| newer notes                           | 1, or 2 if there are more than 100 |
| a thread                              | 2, or 3 if the note is a reply |
| the replies to its replies            | 1 for each of up to 5 replies that have any |
| more replies                          | 1                             |
| going to a page that was shown before | the same as for that page; 1 more for each part of a list further down that one looks at |
| the first page of an account in a document | besides its own, those of its notifications, its other timelines and its profile, and of a timeline of up to 3 other accounts, once |
| a profile with notes                  | 2, or 1 if the profile is cached; 1 more if the user has moved |
| more notes of a user                  | as for a timeline             |
| followers, or followed users          | the same as for a profile     |
| more of them                          | 1                             |
| the requests to follow the account    | 1                             |
| following, unfollowing, cancelling    | 2, or 3 if the user has moved |
| accepting a request                   | 1                             |
| rejecting a request                   | 2                             |
| the first page of notifications       | 1 for the list, and 1 to `i`; 2 more for the list and 1 to mark, if any are unread |
| older notifications                   | 1                             |
| an open page, for all tabs of an account together | 1 WebSocket, and 1 to `i` when it opens and every 5 minutes |
| a list of notes or notifications on the screen that no stream tells of, such as on a profile | 1 in a minute |
| each time the stream becomes live     | 1 for each tab that shows a timeline or notifications, and up to 2 more after a gap |
| a new note that replies to another one, or passes on one that may be hidden | 1 |
| other reactions to a note, or votes   | 1, at most once in 10 seconds for a note |

The columns of advanced mode cost what their pages would, each once when it is
first on the screen, and four at a time. All columns of an account that are
live count as one tab for the WebSocket and as one each for catching up.

The list of emoji comes on top, once in 15 minutes for each server.

For an account on a Mastodon server:

| What                                  | Calls to the server           |
|---------------------------------------|-------------------------------|
| a page of a timeline or of posts of a user, older or newer ones | 1, and 1 if there are replies |
| a thread                              | 2                             |
| more replies                          | 1                             |
| a profile                             | 2, or 0 if it is cached; 1 more for a user of another server whom the server does not know yet |
| followers, or followed users          | 2, or 3 if there are none     |
| the first page of notifications       | 4, and 1 if there are replies; 4 more to mark, if any are unread |
| older notifications                   | 1, and 1 if there are replies |
| an open page                          | 1 WebSocket; 2 in a minute, and 1 for each 20 posts that show, 5 at most |
| a new post that replies or quotes     | 1                             |
| a list of posts or notifications on the screen | 1 in a minute, and 1 if there are replies |
| the requests to follow the account    | 1                             |
| following, unfollowing                | 3; up to 2 more if it is refused |
| withdrawing a request                 | 4                             |
| accepting or rejecting a request      | 1                             |
| the composer                          | 1, and 1 for a reply or a quote |
| posting                               | 1; 1 more if there are recipients, for the post it replies to or quotes, for each file, for each other name in a private mention, and if it comes without a language |
| a file                                | 1, 1 more a second while the server works on it, and 1 if it is described later |
| boosting                              | 2                             |
| taking a boost back                   | 1 by the post, 2 by the boost |
| making a favourite, taking it back    | 1                             |
| voting                                | 3                             |
| deleting a post                       | 2                             |

The details of the server come on top, once in 15 minutes at most.

Misskey itself does not limit these endpoints, but for the list of
notifications; a proxy in front of it may limit any. The list has 30 calls
in 30 seconds for an account, across all its clients. That is ten looks at
the first page with unread ones, or thirty without. If the limit is
reached before the mark, nothing is marked, and the reader is told.

## Writing notes

`service.Post` is the content of a note, a reply or a quote. It can be
stored as JSON and posted later: files are named by their ids in the
account's drive, recipients by theirs on the server, and the end of a poll
counts from the time of posting.

### Posting once

`Post` and `Renote` take a key that the caller makes up for each note
([decision](decisions/2026-12-28-posting-once.md)). The table `submissions`
has a row for it before Misskey is asked.

| What became of it        | The same key again                         |
|--------------------------|--------------------------------------------|
| it was posted            | gives that note                            |
| Misskey refused, or nothing was sent | posts, as the row is deleted   |
| it is being sent         | `ErrStillSending`                          |
| nobody knows             | `ErrOutcomeUnknown`, without asking Misskey |
| the content was another  | `ErrKeyUsed`, whatever became of it        |
| it was scheduled         | `ErrAlreadyScheduled`                      |

- A row that says for two minutes that it is being sent is from a process
  that has ended, so nobody knows. Posting itself takes a minute at most.
- Posting goes on if the browser goes away. Otherwise closing a tab would
  make the outcome unknown.
- Once Misskey has made a note, nothing is an error any more. If it
  describes the note in a way that cannot be shown, the answer has only its
  id.
- `Schedule` takes the key of a draft too. Sending a scheduled post does
  not use the table ([section 7](07-scheduler.md)).
- Rows are removed after a week, but not before the scheduled post of the
  same key: its draft would be posted twice. They have hashes of the key and
  of the content and the id of the note, but no text.

misskey.io's variant recognizes a note by itself: if the same account sends
the same content again within a minute, it answers with the first note. So
two notes with the same text, meant as two, become one there, and mikao
shows that one for both. If the first was deleted meanwhile, the answer is
no clear one, and the outcome counts as unknown.

Reactions need no key: the same one twice is refused, and mikao takes that
for success. A new reaction replaces an earlier one, which the server does by
itself: if mikao removed that first and the second call failed, it would be
lost. Neither do votes and deletions, which happen once at most.

A server that does not accept a reaction takes a heart, also in place of an
earlier reaction. So a note says of each of its reactions whether the account
can react with the same (`usableFor`): with emoji of Unicode, and with custom
ones that the account's server has and that the note accepts. Of another
server's emoji, that goes for the one of the same name
([decision](decisions/2026-12-29-reacting-like-others.md)). Emoji that take a
role are not offered there, as mikao does not know the roles of the account;
the picker has them.

### With several accounts

`CrossPost` in `internal/service/crosspost.go` has up to ten accounts of a
user post a new note. Each posts one of its own, through `Post`, with a key
of its own. There is no record of the whole
([decision](decisions/2026-12-29-cross-post-keys.md)): what became of it is
what became of each account.

1. All connections must exist and belong to one user, for whom the actor may
   use them. Otherwise nothing is done, and nobody learns which is missing.
2. Keys that were used before are looked up. This comes before all checks: an
   account that has posted, and was disabled since, must not look as if it had
   not.
3. The others are checked. If one does not fit, nothing is sent now, and the
   author sees which one and why.
4. They post at once, those on one server one after the other.

An account has one of these outcomes:

| Outcome     | Was it posted? | May it be sent again?                    |
|-------------|----------------|------------------------------------------|
| `posted`    | yes            | gives the same note                      |
| `sending`   | perhaps        | one can ask what became of it            |
| `unknown`   | perhaps        | only with a new key, if a person says that it was not posted |
| `refused`   | no             | yes, once the reason is gone             |
| `not_sent`  | no             | yes; it was fine, but another one was not, or its server was too slow with those before it |

- What several accounts post cannot be undone or be all or nothing: a server
  can refuse after another one has posted.
- It goes on if whoever asked goes away or gets tired of waiting.
- One visibility holds for all. Direct notes, notes that stay on their server,
  replies, quotes and renotes are refused, as they are about one server.
- **A text for accounts on several servers cannot name users without their
  server** ([decision](decisions/2026-12-29-cross-post-texts.md)). An account can
  have a text of its own. The content warning and the poll are for all.
- `CheckCrossPost` does step 3 alone, and warns of custom emoji that a server
  does not have, and of Misskey's markup where it shows as it is written
  (`Abilities.Markup`). It runs while somebody writes, so it asks a server for
  nothing that is not kept. Files need not be uploaded for it.
- What is marked as sensitive is so everywhere. Some servers mark the note and
  others each file, so an account gets the mark that its server knows. If the
  whole note is to be sensitive and a file has no mark in the drive of another
  account, that account is refused.
- Each account needs its own copy of a file
  ([decision](decisions/2026-12-29-cross-post-files.md)).
- Who follows several of the accounts sees the note several times, and
  everybody can tell that the accounts belong together. Servers may take it for
  spam. mikao says the first two, and does nothing against the limits of
  servers.

### Who sees it

Before a reply, quote or renote, the service reads the other note and
allows only what `audienceFor` returns. That costs one call, and holds for
pages, commands and whatever comes later.

- A reply, quote or renote is never visible to more people than the other
  note. Misskey has the same rule, but changes the visibility without a
  word.
- A reply in a channel must be public, and stays on the server. Misskey
  publishes it even if it was asked for a direct one. On a server where notes
  cannot stay, those in channels do not either, and a reply to one is not in
  the channel. It follows the visibility of the note there, like any reply. A
  note in a channel that itself stays on its server always has the first rule.
- Direct notes cannot be quoted or renoted, and those for followers only
  by their author. What stays on its server does so with its replies.
- A note that is to stay on its server is sent only if the server says that
  it takes `localOnly` ([decision](decisions/2026-12-29-notes-that-stay.md)).
  Otherwise it is refused before anything is sent, and so is one that has to
  stay because the other note does. The composer offers the option where it
  exists. If mikao could not find out in time, it offers it too, and says that
  the note is only sent if the server confirms it. A draft that has the option
  keeps it on any server, so that its author decides.
- Once a note is made, what the server says of its visibility, and of whether
  it stays there, is compared with what was asked for. If it differs, the
  author is told at once, on every server: Misskey itself shows notes of
  silenced users, or with certain words, only in home timelines. This is no
  error, as the note is made and must not be made again. The answer has it as
  `warning`, and a scheduled post as the problem `other_audience`.
- Some servers want to know who finds a note by searching. mikao sends what
  the account's setting says, and otherwise that nobody but the author does
  ([decision](decisions/2026-12-29-searchability.md)).
- Misskey sends a direct reply to the author of the other note only. Users of
  other servers whom the text mentions get it too, while those of its own server
  cannot read it. `ReadComposer` returns the others who take part,
  up to 20, so that they can be named and included.
- mikao deletes only what the account itself has written. Misskey lets
  moderators delete the notes of others.
- What another account of the same user has written can be deleted wherever a
  copy of it shows, by the account that has written it
  ([decision](decisions/2026-12-30-notes-of-ones-other-accounts.md)).
  `FindOriginal` in `internal/service/copies.go` goes by the ActivityPub ID of
  the copy, whose origin and author must be those of a connection. It never goes
  by the host in the name of the author: a Mastodon server can have names under
  another domain than its address. Then it asks the server of that account, and
  only what this says is shown and deleted. Misskey's IDs are
  `/notes/<id>`. Mastodon's are `/users/<name>/statuses/<id>` or
  `/ap/users/<id of the account>/statuses/<id>`.
- `FindCopies` adds the notes that other accounts posted together with it, by
  the table `note_copies`
  ([decision](decisions/2026-12-30-deleting-everywhere.md)). Each account reads
  its own. That has eight seconds, so that a server which is down does not keep
  the rest from being deleted.
- Some servers delete the replies to a note and quotes of it along with it,
  and what replies to those, whoever wrote them. Nothing tells which servers
  do. So mikao warns of it on every server before it deletes a note.

A renote is taken back by deleting it by its own id. Misskey's
`notes/unrenote` would delete the account's quotes of the note too.

After a reaction or a vote the note is read again, since Misskey takes a
heart for a reaction that it does not accept. A Mastodon server gives the post
in its answer to a favourite.

What a list of notes says of one's own votes may not have been put together
for this reader; what `notes/show` says is. Where that can be so, mikao
shows no "your vote" in lists and offers to vote. Who has voted already is
told so by the server. It takes a server for one of these if its notes have polls but no
`hasPoll`, or if its users have the field `mandatoryCW`.

### Uploads

A file is passed on while it is read and never kept, neither in memory nor
on disk. Its size must be known in advance. It is limited to what the
server says, and to 1 GiB. A user uploads three files at once; further
ones wait for up to 30 seconds. Misskey accepts 120 files an hour. A file
that is not used in the end stays in the account's drive. Mastodon has none:
the server deletes such a file after a day.

A server may take a file for one that it has got a moment ago, and answer
with that. Then the file gets the description that was given last, also in
the notes that have it already.

The limits of a server for texts and files come from its details, for
which nobody waits longer than two seconds. Without them, Misskey decides.

## Caching

Answers are cached briefly to absorb repeated page loads. `internal/cache`
has two parts, for what depends on who asks and for what does not
([decision](decisions/2026-12-28-two-caches.md)).

| Answer         | Kept for   | Where  | Reason                          |
|----------------|------------|--------|---------------------------------|
| profiles       | 1 minute   | Redis  | going back and forth between pages; what the user does in other programs shows soon |
| number of unread notifications, and whether there are follow requests | 50 seconds | Redis | a call for each account; a browser asks once a minute |
| server details, of Mastodon servers too | 15 minutes | memory | only an administrator changes them |
| what the server takes with a new note: whether it can stay there, and who finds it | 15 minutes | memory | it changes only with the software; before a note is sent that is to stay, the server is asked again |
| emoji          | 15 minutes | memory | the same, and big servers have thousands |

Everything else is asked for each time. Timelines, threads and
notifications must be fresh. When a server is connected, its address is checked with a
new call.

### Per connection

- Everything read with a key is stored under the connection and the
  generation of its key. No other connection finds it, even one to the
  same account, and neither does the connection once it has a new key.
- The cache is reached only through the account that `useConnection`
  hands out, so the database decides first whether the actor may use it.
- After a change that shows in a cached answer, such as following
  somebody, the operation calls `changed`, also if the outcome is
  unknown. That makes all entries of the connection invalid, for every
  process. An answer that is still on its way is not kept either, but
  another process may show it to those who already wait for it. If Redis
  cannot be told, this process does without the connection's entries
  until they have expired; others may show an old one until then.
- Errors are not cached, except that the number of unread notifications
  is not known.
- An answer that contains the key is refused.
- An entry has a mark of the type it holds, so an entry of another
  version of mikao counts as missing.

### Per server

- These calls are made without a key. The function that makes them is
  told only the server.
- The list of emoji has their categories, aliases and restrictions too,
  for choosing one.
- Users choose the servers. An entry is counted for the user who caused
  it. Someone who brings in too much loses their own entries first, and
  the emoji of one server are cut at a fixed size.
- At most 2 of these calls run at once for a user, and 8 in all, for
  details and emoji together. A call counts until its answer has been
  read and decoded, also when nobody waits for it any more. So slow
  servers with long answers cannot fill the memory. The numbers are those
  of one process.
- Further calls wait: first for the user's own, then for those of
  everybody, up to 30 seconds each. A call ends after 30 seconds. A user
  whose servers are slow thus waits for themselves, and others wait only
  while all 8 places are taken, which takes four such users. A server
  that was not asked for lack of time is not marked as failed.
- A failure is kept for 30 seconds, so that not every page waits for a
  server that is down.
- Notes name custom emoji of the account's server, and `emojisNamed`
  finds them in memory. It waits two seconds at most for the list. The
  page is then shown without the emoji, and the next one has them. That
  holds while the call waits for others, too.

Within a process, the same question asked several times at once makes one
call. It goes on if whoever asked first gives up.

## Streaming

`mikao serve` keeps one WebSocket to the server for each connection that
some page is watching, and tells all of those pages what happens. The
code is in `internal/misskey/stream.go`, which speaks with Misskey, and
`internal/service/streams.go` and `hub.go`, which share a WebSocket among
its readers. What is different with Mastodon is
[below](#streams-of-mastodon-servers). The part between mikao and browsers is in
[section 6](06-web.md).

Browsers receive events over a WebSocket rather than server-sent
events: over HTTP/1.1 a browser opens at most six connections to a
site, which several tabs of several accounts would exhaust.

### What Misskey sends

Both supported releases accept the key in the `Authorization` header, so
it never stands in the URL. `read:account` is enough for all that mikao
asks for:

| Asked for            | What comes                                       |
|----------------------|--------------------------------------------------|
| the channel `main`   | new notifications; that all are read; changes of the account, with the number of unread ones and whether there are follow requests |
| the channel of a timeline | its new notes                               |
| changes of a note    | that it has other reactions or votes, was deleted, or was edited on a server that allows it |

- `main` carries more, such as logins with their addresses. mikao reads
  only the types above.
- Misskey confirms a channel if asked to. Only then is a timeline *live*:
  whatever came before has to be asked for with `since`. Changes of a
  note are not confirmed.
- It does not tell that a follow request was rejected. It counts some
  notifications as unread that it neither sends nor shows.
- It tells nothing of new replies to a note, nor of what happened while
  nobody was connected.
- A note from another server gets its id from the time when it was
  written. It can arrive after others that are newer, and `since` does
  not find it then.
- 2026.12.1 watches at most 1536 notes for a WebSocket and allows 32
  channels. 2026.9.0 has no limit on notes, and Sharkey one of 512. Changes
  of the notes that were asked for first do not show then.
- Sharkey does not send a direct note to the timelines of its recipients.
  They get the notification at once, and the note when they load the
  timeline again.
- What a stream sends was not checked for this reader: a note can come with
  another one inside that the account may not read. So mikao asks for the
  note again if it replies to another one, or if it passes on or quotes one
  that is not for everybody, or whose author does not show all notes to
  everybody. If that fails, or if more arrive than there is time for, it
  hides the inner one.

### Streams of Mastodon servers

`internal/mastodon/stream.go` speaks with Mastodon, and `mastodonStream` in
`internal/service/mastodon_stream.go` puts it into the words of the hub.

- The server names the address, which can be on another host. It has to pass
  `internal/netguard` like any other, and goes through the proxy if the server
  does. The token goes there in the `Authorization` header, never in the URL.
- One subscription, `user`, has the home timeline and the notifications, and
  tells of every post in them that was edited or deleted. It is there for every
  page, so that a post changes on others too. `public` and `public:local` are
  added for their timelines.
- **Nothing is confirmed.** A channel counts as live once the server has answered
  a ping and a second has passed without an error
  ([decision](decisions/2026-12-30-streams-of-mastodon.md)). If it refuses
  something, it does not say what, so the WebSocket is closed.
- It ignores a new subscription as long as it has not ended the one before, which
  takes it a moment. So mikao waits a second before it comes back to a timeline.
- It sends what happens before mikao says that it is live. Notifications are left
  out until then: one that was told would make those of the break before look as
  if they had been told as well.
- The jobs of the server make several notifications at once, so mikao keeps each
  for 0.3 seconds and tells them in the order of their ids.
- **The public streams are the same for everybody.** They lack who may quote a
  post, which mikao takes from the policy that comes along, and whether the
  account may and wants to see a quoted one. So `FinishStreamed` asks for a post
  that quotes, and shows nothing of the other one if that fails. The server does
  apply the filters, blocks and mutes of the account.
- `FinishStreamed` also gets the post that a new one replies to, as lists do.
- **It does not tell of favourites, boosts, votes and replies**, nor that
  something was read in another program (`Abilities.TellsAll`). `hub_looks.go`
  asks for that once a minute, and at once when mikao itself has marked
  notifications as read.
- What a filter does with a post depends on where it shows, so pages keep that
  when a post changes.
- Posts that the server holds back or merges later come without a word.
- A post from another server gets its id from when it was written, as with
  Misskey. If it arrives late during a break, it is not found afterwards.
- Mastodon ends a stream whose token was revoked, and answers 401 to the next.
- **Without a stream that works**, mikao tries again as below, and nothing is said
  to be live. Pages ask once a minute, and so does `--follow`.

### Who may have a stream

A stream belongs to one session, one user and one connection with one of
its keys. Two connections never share a WebSocket, not even two to the same
account. The stream ends when any of these does:

- Every operation that can end one of them says so after it is committed,
  in this process and through Redis ([section 8](08-data.md)). That
  usually takes milliseconds, also after a command.
- Whether it may go on is also asked of the database every 30 seconds. So
  30 seconds is the limit if Redis is down, if a message was lost, or if a
  session expires.
- If the database cannot tell, it is asked twice more, and then the stream
  ends.

Misskey answers 401 to a WebSocket whose key is wrong or lacks
`read:account`. It does not always end an open one when its key is
revoked: 2026.12.1 closes it with code 1008, 2026.9.0 keeps sending. So
mikao closes the WebSocket itself. After a 401, a 403 or the code 1008 it
calls `i`, as only Misskey's own error says that the key is to blame.

What a stream sends goes through `complete` or a `completion`, and then
through `api.NewNote` or `api.NewNotification`, like everything else. A
server that repeats the key loses the WebSocket.

### Notes that change

Misskey tells that somebody has reacted or voted, but not what the note is
like now. The same goes for an edited note. mikao reads the note again
([decision](decisions/2026-12-28-changed-notes.md)): 2.5 seconds after the
first change, at most one note a second for each connection, and the same
one every 10 seconds. A note that was deleted needs no call.

### Limits

- A user has at most 20 open streams, and a process 2000. There are never
  more WebSockets to servers than that. A tab in advanced mode has one for each
  account that it shows, 8 at most.
- A stream can follow all timelines of its account at once. The server is asked
  for each only once, however many streams follow it.
- The WebSocket goes through `internal/netguard`. A message may have
  1 MiB. A server that sends more than about 100 messages or 1 MiB in a
  second, after a burst, is read more slowly.
- What waits to be processed is limited to 256 messages and 4 MiB; beyond
  that the WebSocket is closed.
- What a reader has not taken yet is limited to 256 events and 2 MiB.
  Beyond that the reader is dropped, and nobody else waits. They come back
  and catch up.
- A stream watches 700 notes at most, and a connection 1500. Changes of
  further ones do not show. Several columns of one account share this limit.

### Breaking off

- The WebSocket closes 15 seconds after its last reader has left, who may
  just be going to the next page.
- Every 30 seconds mikao pings the server, which has 15 seconds to answer.
- After a failure it waits between one and two seconds, and twice as long
  each time, up to 5 minutes. The time is random, so that not all come back
  at once when a server has restarted. It begins anew once a WebSocket has
  lasted for a minute. The log has the first failure in a row, and that it
  is back.
- Readers are told when it breaks off and when it is live again.

`FollowTimeline` and `FollowNotifications` are for the command line. While
there is no stream, they ask once a minute. They
catch up by themselves: up to 1000 entries, then they say that some are
missing and go on with the newest 100.

### What others see

Mastodon does not show whether an account is online
(`Abilities.ShowsOnline`). Misskey shows an account as online for ten minutes after a WebSocket was
opened, and as long as it is open. Calls do not have this effect. So an
account looks online to others while its owner has one of its pages on the
screen, and while `--follow` runs, as with Misskey's own client. It does
not if the account hides its online status in the settings of Misskey. The
page of connections tells so.

Advanced mode makes several accounts live at the same moments, by which others
could find out that they belong together. So the menu of a column can keep an
account from being live in columns. Its pages in simple mode still make it so.
