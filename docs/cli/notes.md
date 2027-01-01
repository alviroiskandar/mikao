# Notes, timelines and follows

Reading, writing, scheduling and following with a connected account. How
to run `mikao` and connect accounts is in the [guide](README.md), and
all options are in the [reference](reference.md).

Every command here needs `--account <user>@<host>`; there is no default
account. If several users have connected it, `--owner` names
[one of them](README.md#several-users-with-the-same-account). The audit
log gets an entry for each use of an account, but never the text of a
note.

## Reading

### Timelines

The timelines are `home`, `local`, `social` and `global`.

```console
$ mikao timeline home --limit 3 --account alice@misskey.example
Bob (@bob), 2026-12-29 02:35:34 +00:00, public
    ID: avbnrhevhskc000p
    Replies to: avbnrhddhskc000l by @alice: Good morning!
    @alice Good morning! Did you sleep well?

Bob (@bob), 2026-12-29 02:35:34 +00:00, public
    ID: avbnrhelhskc000o
    Content warning: The end of my last story
    "mikao note show" shows the content.

Bob (@bob), 2026-12-29 02:35:34 +00:00, public
    ID: avbnrhe0hskc000n
    What shall I draw next?
    Choice 1: A cat (0 votes)
    Choice 2: A sleeping cat (0 votes)
    Choice 3: A dog (0 votes)
There may be more; continue with --after avbnrhe0hskc000n
```

The first line of a note says who wrote it, when, and who can see it.
Everything else is indented, so no text can pass for another note.

To go on to older notes, run the same command with the `--after` that it
prints at the end. `--since <id>` prints the notes that are newer than
one you have seen.

On Mastodon, a filter of the account that warns takes the content away,
and one that hides leaves the whole note out.

### Waiting for new notes

```sh
mikao timeline home --follow --account alice@misskey.example
```

prints new notes as they arrive, the oldest first, until you press
Ctrl-C. Add `--since <id>` to begin after a note that you have seen.
`mikao notifications --follow` does the same with notifications.

If the connection breaks, mikao connects again and prints what it has
missed. If that is too much, it says that some are left out. While it
waits, others can see an account on a Misskey server as online. In
scripts, follow like [this](scripts.md#following).

### Popular hashtags

Show the hashtags that many use at the time on the server of an account, the
most popular first:

```console
$ mikao hashtags --account alice@misskey.example
HASHTAG    USERS
#caturday  12
```

`mikao hashtag` shows the notes with one of them, or with any other. The name
needs no `#`, which shells take for the beginning of a comment:

```sh
mikao hashtag caturday --account alice@misskey.example
```

It takes `--after`, `--since` and `--limit` like a timeline.

### A note and its replies

```console
$ mikao note show avbnrhddhskc000l --account alice@misskey.example
Alice (@alice), 2026-12-29 02:35:34 +00:00, public
    ID: avbnrhddhskc000l
    Good morning!
    1 reply, ❤ 1

Replies:
    Bob (@bob), 2026-12-29 02:35:34 +00:00, public
        ID: avbnrhevhskc000p
        Replies to: avbnrhddhskc000l by @alice: Good morning!
        @alice Good morning! Did you sleep well?
```

This also shows the notes it replies to, and what is behind a content
warning or a filter.

### Profiles

```console
$ mikao profile show bob --account alice@misskey.example
Bob (@bob)
    ID: avbnqq2ehskc0004
    Relation: followed by the account, follows the account
    Notes: 4
    Followers: 1
    Following: 1
    Registered: 2026-12-29 02:34:59 +00:00
    Page: https://misskey.example/@bob
    Location:
        Kyoto
    Description:
        I draw cats.
        Every day, a new one.
```

`bob` is a user of the account's own server. For others, write
`bob@another.example`. `profile notes` prints the notes of a user, with
`--replies` also those to others. `profile followers` and
`profile following` list users.

### Notifications

```console
$ mikao notifications --limit 2 --account alice@misskey.example
2026-12-29 02:35:34 +00:00, @bob replied
    ID: avbnrhfshskc000s
    Bob (@bob), 2026-12-29 02:35:34 +00:00, public
        ID: avbnrhevhskc000p
        Replies to: avbnrhddhskc000l by @alice: Good morning!
        @alice Good morning! Did you sleep well?

2026-12-29 02:35:34 +00:00, @bob ❤ reacted to a note
    ID: avbnrhfphskc000r
    Alice (@alice), 2026-12-29 02:35:34 +00:00, public
        ID: avbnrhddhskc000l
        Good morning!
        1 reply, ❤ 1
Unread: 7
There may be more; continue with --after avbnrhfphskc000r
```

Reading them marks nothing as read. This does, and prints nothing if all
is well:

```sh
mikao notifications mark-read --seen avbnrhfshskc000s --account alice@misskey.example
```

It marks all of them, as Misskey cannot do less. With `--seen`, it first
looks whether there are newer ones than that. If so, it marks nothing
and ends with the exit code 4. Notifications that arrive at the same
moment are printed, as they may be marked as read, too.

On Mastodon, this moves a marker that other programs use as well, and
what arrives at the same moment stays unread. A Mastodon server can also
hold back some notifications; the command then says how many and where
to see them.

## Writing

### A note

```console
$ mikao note post "Hello from the command line" --account alice@misskey.example
Posted as alice@misskey.example:
    Alice (@alice), 2026-12-29 02:35:39 +00:00, public
        ID: avbnrl65hskc000x
        Hello from the command line
```

With `-` as the text, it comes from standard input. That is best for
several lines, and for text that your shell would change, such as `$`
and `!`:

```sh
mikao note post - --account alice@misskey.example <note.txt
```

If a command fails, look at the timeline before you repeat it, unless
its message says plainly that the note was not posted.
[Which errors are safe](scripts.md#posting-once).

What is said here holds for Misskey and its forks. See also what is
different [with Mastodon accounts](#with-mastodon-accounts).

### Who can see it

| `--visibility` | Who                                                       |
|----------------|-----------------------------------------------------------|
| `public`       | everybody; the default for a new note                     |
| `home`         | everybody, but it shows only in home timelines and on your profile |
| `followers`    | followers                                                 |
| `specified`    | the users you name with `--to`, and those the note mentions |

```console
$ mikao note post "Lunch at noon?" --visibility specified --to @bob --account alice@misskey.example
Posted as alice@misskey.example:
    Alice (@alice), 2026-12-29 02:35:43 +00:00, specified
        ID: avbnro2ghskc0014
        Lunch at noon?
```

- Replies, quotes and renotes take the visibility of the other note, and
  are refused if you ask for a wider one.
- `--local-only` keeps a note on the server of the account. yojo-art
  cannot do that, so mikao refuses it there.
- `--cw <text>` hides the note behind a content warning.

### Replies, quotes and renotes

```console
$ mikao note reply avbnrhdrhskc000m "What a lovely cat" --account alice@misskey.example
Posted as alice@misskey.example:
    Alice (@alice), 2026-12-29 02:35:40 +00:00, public
        ID: avbnrlnuhskc000y
        Replies to: avbnrhdrhskc000m by @bob: Today's cat sleeps on the keyboard.
        What a lovely cat
```

```console
$ mikao note renote avbnrhdrhskc000m --account alice@misskey.example
Renoted as alice@misskey.example:
    Alice (@alice), 2026-12-29 02:35:44 +00:00, public
        ID: avbnrop6hskc0016
        Renote of:
            Bob (@bob), 2026-12-29 02:35:34 +00:00, public
                ID: avbnrhdrhskc000m
                Today's cat sleeps on the keyboard.
                1 reply
```

`mikao note quote <id> <text>` is a renote with a text of your own. It
takes the same options as a reply.

A reply to a `specified` note goes to everybody who got that one. The
command says if some of them are left out.

### Files

The tool opens files inside its container, which cannot see those of the
host. So run it in a
[container of its own](README.md#in-a-container-of-its-own) that is
given the directory:

```sh
cd /srv/mikao
docker compose run --rm --no-deps -e MIKAO_OPERATOR="$USER" \
    --volume "$HOME/pictures:/files:ro" \
    cli note post "My cat" --account alice@misskey.example \
    --file /files/cat.png --description "A cat asleep on a keyboard"
```

```text
Posted as alice@misskey.example:
    Alice (@alice), 2026-12-29 02:35:52 +00:00, public
        ID: avbnrv0lhskc001l
        My cat
        File: https://misskey.example/files/a7f8e29f-744f-430d-97a6-a53a12524b85 (image/png) A cat asleep on a keyboard
```

- The user of the container must be able to read the file. In production
  that is whoever installed mikao, and in the development stack a user
  who can only read files that everybody can (`chmod a+r`).
- Repeat `--file` for several files. The first `--description` belongs
  to the first file, and so on. `--sensitive` marks all of them.
- If the note is refused after a file was uploaded, the file stays in
  the drive of the account, but for Mastodon. The command says so.

### Polls, votes and reactions

```console
$ mikao note post "Tea or coffee?" --choice Tea --choice Coffee --open-for 24h --account alice@misskey.example
Posted as alice@misskey.example:
    Alice (@alice), 2026-12-29 02:35:42 +00:00, public
        ID: avbnrnhbhskc0013
        Tea or coffee?
        Choice 1: Tea (0 votes)
        Choice 2: Coffee (0 votes)
        The poll ends: 2026-12-30 02:35:42 +00:00
```

Vote with the number of the choice. A vote cannot be taken back.

```console
$ mikao note vote avbnrhe0hskc000n 2 --account alice@misskey.example
Voted as alice@misskey.example:
    Bob (@bob), 2026-12-29 02:35:34 +00:00, public
        ID: avbnrhe0hskc000n
        What shall I draw next?
        Choice 1: A cat (0 votes)
        Choice 2: A sleeping cat (1 vote), chosen
        Choice 3: A dog (0 votes)
```

React with an emoji, or with `:name:` for one that the server has
itself. It replaces the reaction you had. `note unreact` takes it back.

```console
$ mikao note react avbnrhdrhskc000m ❤ --account alice@misskey.example
Reacted as alice@misskey.example:
    Bob (@bob), 2026-12-29 02:35:34 +00:00, public
        ID: avbnrhdrhskc000m
        Today's cat sleeps on the keyboard.
        1 reply, ❤ 1 (one is yours)
```

Show who reacted, the latest first. `--reaction` shows only those with one
kind, as the note names it. There can be fewer than the note counts, as a
server names only users whom it knows:

```console
$ mikao note reactions avbnrhdrhskc000m --account alice@misskey.example
USER    NAME  REACTION
@alice        ❤
```

### With Mastodon accounts

- A new post takes its visibility and its language from the settings of
  the account on its server, unless you give `--visibility`. So do
  replies and quotes, but never wider than the other post.
- What Mastodon calls quiet public is `home`, and a private mention is
  `specified`.
- A post tells nobody of itself but those whom its text names. mikao
  writes the names for you, in front of the text: those of `--to`, and
  in a reply the author and all whom the other post names.
- A private mention goes to those of `--to` and, as a reply, to those who
  take part. If the text names somebody else, nothing is posted.
- The author of a post that you quote is told of it, and can read yours
  even if it is only for followers.
- `--sensitive` is about the post with all its files. Without it, the
  settings of the account count; `--sensitive=false` says no.
- Polls need `--open-for`. One votes only once: name all choices that you
  want, as in `mikao note vote <id> 1 3`.
- `note react <id>` makes a post a favorite.
- The server deletes a file after a day if no post has it. So a post with
  files can be scheduled at most 23 hours ahead.

### Deleting

```console
$ mikao note delete avbnrl65hskc000x --account alice@misskey.example
Depending on the server, replies and quotes by others may be deleted with it. Delete the note avbnrl65hskc000x ("Hello from the command line") of alice@misskey.example for good? [y/N] y
Deleted as alice@misskey.example: avbnrl65hskc000x
```

With the ID of your renote, and not that of the original, this takes
back the renote.

If another account of the same user has written the note, and the one you
name only sees a copy, the original is deleted by the account that has
written it. The question and the output name that account.

If you posted the note with several accounts, the others are named, with
the IDs of their notes. `--everywhere` deletes those too:

```console
$ mikao note delete avbnrl65hskc000x --account alice@misskey.example --everywhere --yes
alice@misskey.example: deleted avbnrl65hskc000x
news@another.example: deleted 116754321098765432
```

Each account has a result of its own. The exit code is 7 if some notes were
not deleted, and 5 if a server gave no clear answer. The note that you named
may be gone then, so the commands to try again with the others are printed.
They do no harm if a note is gone after all. A note that its server cannot
show stays, as you could not see what you delete. To delete only some of them, name each with its own account.

mikao knows what was posted together since it has this option, and what was
scheduled together up to a week before.

## Scheduling

```console
$ mikao schedule post "Happy new year!" --at 2026-12-31T18:00 --account alice@misskey.example
The time has no offset, so it is taken as 2026-12-31 18:00:00 +00:00, by the time zone of this system.
Scheduled as alice@misskey.example:
    ID: 01a2bfa7-5b62-7fc8-bbb9-f3ed7a1c94df
    Time: 2026-12-31 18:00:00 +00:00
    State: pending
    Visibility: public
    Text:
        Happy new year!
```

**Say which time zone you mean.** Write the offset at the end of the
time: `2026-12-31T18:00+09:00`, or `Z` for UTC. Without one, the time
zone of the container counts, which is UTC unless you
[set another](README.md#running-it). The command prints how it took the
time. It refuses a time that does not exist or comes twice because
clocks are changed.

`schedule reply` and `schedule quote` work like those of `note`, and all
three take the same options. Files are uploaded right away. mikao itself
sends the post, so it has to run at that time.

```console
$ mikao schedule list --account alice@misskey.example
TIME                        STATE    ID                                    TEXT
2026-12-31 09:00:00 +00:00  pending  01a2bfa7-5d22-773b-a7bb-fedb88a357d2  Happy new year!
2026-12-31 18:00:00 +00:00  pending  01a2bfa7-5b62-7fc8-bbb9-f3ed7a1c94df  Happy new year!
```

`schedule edit` changes only what you name:

```console
$ mikao schedule edit 01a2bfa7-5d22-773b-a7bb-fedb88a357d2 --at 2027-01-01T00:00+09:00 --cw "About the new year" --account alice@misskey.example
Changed as alice@misskey.example:
    ID: 01a2bfa7-5d22-773b-a7bb-fedb88a357d2
    Time: 2026-12-31 15:00:00 +00:00
    State: pending
    Visibility: public
    Content warning: About the new year
    Text:
        Happy new year!
```

`schedule cancel` asks, then deletes the text.

### When a post was not sent

`schedule list` also shows what became of posts:

```console
$ mikao schedule list --account alice@misskey.example
TIME                        STATE    ID                                    TEXT
2026-12-29 02:39:00 +00:00  unknown  01a2bfab-2d48-7657-a816-cdb531f61015  The new picture is ready
2026-12-29 02:41:00 +00:00  failed   01a2bfab-7b5b-7614-b265-927ebde11f66  Please keep it
2026-12-31 15:00:00 +00:00  pending  01a2bfa7-5d22-773b-a7bb-fedb88a357d2  About the new year
2026-12-29 02:36:00 +00:00  posted   01a2bfa7-afa6-7b97-840f-6c5f1c749754  note avbns7awhskc001n
```

**`failed`** means that it was not posted, and will not be by itself.
`schedule show` says why. Repair it with `schedule edit`, which also has
it sent, or send it as it is with `schedule retry`. A post that could
not be sent for an hour fails as well, so that nothing appears long
after its time.

```console
$ mikao schedule show 01a2bfab-7b5b-7614-b265-927ebde11f66 --account alice@misskey.example
Scheduled post of alice@misskey.example:
    ID: 01a2bfab-7b5b-7614-b265-927ebde11f66
    Time: 2026-12-29 02:41:00 +00:00
    State: failed
    Problem: The note that it replies to or quotes was deleted, or cannot be read any more.
    Visibility: public
    Replies to: avbnwycvhskc001q
    Text:
        Please keep it
```

```sh
mikao schedule edit 01a2bfab-7b5b-7614-b265-927ebde11f66 --no-reply --account alice@misskey.example
```

**`unknown`** means that the server gave no clear answer, so the note
may be there or not. Posts are also in this state after a
[backup was restored](../setup.md#restoring). mikao never sends them
again by itself. Look for the note on the server, then say what you
found:

```console
$ mikao schedule resolve 01a2bfab-2d48-7657-a816-cdb531f61015 not-posted --account alice@misskey.example
To be sent as alice@misskey.example:
    ID: 01a2bfab-2d48-7657-a816-cdb531f61015
    Time: 2026-12-29 02:41:24 +00:00
    State: pending
    Visibility: public
    Text:
        The new picture is ready
```

`not-posted` sends it, at its time or now if that is over. If the note
was there after all, it is there twice. `posted` deletes the text and
sends nothing.

## With several accounts

```console
$ mikao crosspost post "The new release is out" --account alice@misskey.example --account news@another.example
alice@misskey.example: posted, note avbnrl65hskc000x
news@another.example: posted, note avbnrl66hskc000y
```

The accounts must belong to one user, and there can be ten. The options
are those of `note post`, but for `--to` and `--local-only`; replies and
quotes are not possible.

- Nothing is posted before all accounts have been checked. After that, one
  server can still refuse what others have posted. The exit code is 7
  then, and the last line names the accounts with which you can
  [try again](scripts.md#posting-once).
- **Write names of users with their server**, as in
  `@bob@misskey.example`. `@bob` is somebody else on each server, so mikao
  refuses it if the accounts are on several.
- `--text news@another.example="New release!"` gives one account a text of
  its own.
- Files are uploaded once for each account. For a later time, mind that a
  Mastodon server deletes them after a day.
- The accounts can be on Misskey and Mastodon servers. Warnings say if a
  server lacks an emoji of the text or shows markup as it is written.
- Who follows several of the accounts sees the note several times, and
  everybody can tell that they belong together.

### Later

With `--at`, each account gets a scheduled post: all of them or none. After
that, each is sent for itself. `mikao schedule` works with every single
one, and shows which belong together. These two are for all of them; name
any one:

```sh
mikao crosspost edit 01a2bfa7-5d22-773b-a7bb-fedb88a357d2 "New text" --account alice@misskey.example
mikao crosspost cancel 01a2bfa7-5d22-773b-a7bb-fedb88a357d2 --account alice@misskey.example
```

If one of them is out already, `edit` changes nothing, unless you add
`--rest`. `cancel` stops all that it still can, and says which were too
late.

### Saved choices

```sh
mikao crosspost sets save "Project news" --account alice@misskey.example --account news@another.example
mikao crosspost post "The new release is out" --set "Project news"
mikao crosspost sets list --owner alice
```

If an account was removed since, nothing is posted with the choice until
you have saved it again.

## Following

```console
$ mikao follow carol --account alice@misskey.example
alice@misskey.example has asked to follow carol, who has not answered yet.
```

```console
$ mikao unfollow bob --account alice@misskey.example
Have alice@misskey.example no longer follow bob? [y/N] y
alice@misskey.example does not follow bob.
```

`unfollow` also takes back a request that was not answered.

If the account approves its followers, answer them like this:

```console
$ mikao follow-requests list --account alice@misskey.example
USER    NAME
@carol  Carol
@team   The team
```

```console
$ mikao follow-requests accept carol --account alice@misskey.example
accepted carol
```

`follow-requests reject` turns a request down.
