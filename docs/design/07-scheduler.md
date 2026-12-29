# 7. Scheduled posts

mikao schedules posts itself
([decision](decisions/2026-12-28-own-scheduler.md)). Misskey can too, but
its default policy allows an account one scheduled note, and automation
will need a scheduler in any case. In exchange, posts scheduled here do not
appear in Misskey's own list, and they are sent late if mikao was not
running.

A post is in one of these states:

| State       | Meaning                                     | What its owner can do |
|-------------|---------------------------------------------|-----------------------|
| `pending`   | waits for its time                          | change, cancel        |
| `sending`   | the server is being asked                   | wait                  |
| `posted`    | with the id of the note                     | confirm to know of a problem |
| `failed`    | it was not posted, and will not be by itself | change, send now, discard |
| `unknown`   | it may have been posted or not              | say which, discard    |
| `cancelled` |                                             |                       |

- `internal/service/scheduled.go` has the operations, and `scheduler.go`
  what sends the posts.
- What is posted is a `service.Post` ([section 5](05-misskey-access.md)).
  The end of a poll counts from the time of posting.
- The text is deleted once the post is posted or cancelled. What is left
  is forgotten after a week.
- What the server would refuse is refused when the post is scheduled or
  changed, such as a text that is too long. It is checked again before the
  post is sent.
- With files, a post of a Mastodon account can be scheduled for 23 hours after
  their upload at most, as the server deletes them after a day
  ([decision](decisions/2026-12-29-files-of-scheduled-posts.md)).
- A post of a Mastodon account that comes without a language gets the one that
  the account has set now, if the server answers, and not the one of its time.

## Sending once

`mikao serve` looks every 5 seconds for posts that are due. Any number of
them may run, and each may end at any moment.

1. It reserves a post, for two minutes. The post stays `pending`, and its
   owner notices nothing.
2. It reads what it takes to send it: the limits of the server, whether it
   can keep a note to itself if this one is to stay there, and the note that
   it replies to or quotes. For a Mastodon server these are also the names of
   the recipients and whether the files are still there.
3. One transaction locks the owner, the connection and the post. It looks
   whether the owner is enabled, the connection can be used and still has
   the same key, and the reservation stands. Then it writes `sending`.
4. Once that is committed, the server is asked, once.
5. The outcome is written down.

Whatever forbids a post, such as changing or cancelling it, or disabling
the user or the connection, is committed either before step 3, and nothing
is sent, or after it. Then a change or cancellation is refused, and says
that it is too late.

If mikao ends in the first two steps, another one takes the post after two
minutes. If it ends later, the post stays `sending`. After two minutes that
counts as `unknown`, whether or not a scheduler has written it down.
Asking the server takes 45 seconds at most.

A sender that was only slow may find its post given up. It can still turn
`unknown` into `posted` or `failed`, which is what the owner wants to know,
but only as long as the owner has not decided. It cannot make it `pending`.

What is left: if a process stands still for more than two minutes between
the last look at the clock and the first byte to the server, and the owner
says meanwhile that the post was not posted, it is posted twice. Only
the server could prevent that. Misskey does not; a Mastodon server is given the
same key again for the same content, and recognizes it for an hour.

The scheduler acts as the owner of the post, through `useConnection` like
everything else. So it may do nothing that the owner may not.
The table `submissions` is not used for sending
([decision](decisions/2026-12-28-record-of-scheduled-posts.md)), but for
scheduling: a draft is scheduled once, however often it is sent, and never
both scheduled and posted.

## Posts of several accounts

`CrossSchedule` in `internal/service/crosspost_scheduled.go` makes a scheduled
post for each account of a [cross post](05-misskey-access.md#with-several-accounts),
all in one transaction or none. They share a `crosspost_id`, and that is all
that joins them
([decision](decisions/2026-12-29-scheduled-together.md)): the scheduler does
not look at it. Each is sent once, has its own state, problem and tries, and
holds up no other.

- The same request again gives the posts of the first time. If only some of
  its keys were used before, or for something else, nothing is scheduled.
- Each counts for the limit of 200.
- One time holds for all. If the server of one account deletes the files before
  it, nothing is scheduled, and the author sees which account is the reason.
- **Changing several** at once changes all that were named or none. If one was
  posted meanwhile, or is being sent, its author decides about the rest.
- **Cancelling several** cancels all that still wait or have failed, whatever the
  others are, and says which were too late. One that is unknown stays: only a
  person can say what became of it.
- Whoever changes a single one gives it a text of its own, which a later change of
  all leaves alone. Files can only be changed for a single one.
- If an account is removed, its post goes and the others stay.
- After a backup was restored, each post is held or not for itself, as always.
- Pages and commands show with each post which others belong to it, and what
  became of them.

## What becomes of a post

| What happens                                | The post                      |
|---------------------------------------------|-------------------------------|
| The server cannot be reached, or fails before the post is sent | is tried again after 30 seconds, then after twice as long each time, up to 10 minutes |
| A Mastodon server still works on a file     | is tried again in the same way |
| The server does not allow so many (429)     | waits as long as the server says, and so do the others of the account |
| The connection or its owner is disabled, or the key is refused | waits until that is repaired |
| Any of these lasts for more than an hour    | fails                         |
| The note it replies to or quotes is gone, or a file, or the server refuses it | fails |
| No clear answer                             | is unknown                    |
| The connection or its owner is deleted      | is deleted; the audit log has the number |

A post is sent up to an hour after its time, and never later by itself
([decision](decisions/2026-12-28-late-posts.md)).

Every page shows how many posts of each account have failed or are
unknown. It counts those too that were posted, but by the server's answer for
others than their author chose ([section 5](05-misskey-access.md)), until the
owner confirms to know that. The page of the scheduled posts is there in every state of the
connection, and so are the operations that need no server.

An unknown post goes back to its own time if the owner says that it was
not posted, or is sent now if that is over.

After a backup was restored, posts wait for their owners if they may have
been sent or changed since ([section 11](11-deployment.md)).

## Limits

- A user can have 200 posts that were neither posted nor cancelled, over
  all accounts, and up to a year ahead.
- One process sends 32 posts at once, but at most 4 of one user, 4 to one
  server and one of an account. The query for the next post leaves out
  those who have that many. A server that does not answer thus holds up
  only posts to itself. It takes eight such servers, of at least eight
  users, to hold up all others, for 45 seconds at a time.
- The posts of an account go out in the order of their times, if one
  process runs.

## Times

A time is stored in UTC. It stays the same moment if its author travels or
the rules of a time zone change.

- In the browser it is entered by the clocks of the browser, whose time
  zone the page names. If clocks are put forward over it, it is refused. If
  they are put back and it comes twice, the author chooses.
- On the command line it has an offset, or the time zone of the system
  counts, and the command says how it took it.
- A time in the past is refused, but for the last five minutes: whoever
  chooses the current minute needs a while to send it. Such a post goes out
  at once.
