# Scripts

What a script needs to know about `mikao`. Copy the function from the
[guide](README.md#running-it) into it: scripts and cron do not read the
startup file of your shell. The examples use [jq](https://jqlang.org).

- Results are on standard output. Questions, hints and errors are on
  standard error.
- The commands that delete or give up something ask first:
  `user delete`, `account remove`, `key abandon`, `note delete`,
  `schedule cancel` and `unfollow`. Without a terminal they refuse with
  the exit code 2, unless you add `--yes`.
- [Secrets](README.md#passwords-tokens-and-codes) come on standard
  input.
- An empty variable is a common mistake. `settings set` and
  `mark-read --seen` refuse an empty value.

## JSON

`--json` works with every command but `version`, `migrate`, `serve`,
`healthcheck` and `completion`. Use it in scripts: the text for people
may change at any time, while fields of the JSON are never renamed or
removed. New ones may be added, so ignore those you don't know. The
fields are those of the [JSON API](../api/README.md).

```sh
mikao timeline home --json --account alice@misskey.example |
    jq -r '.items[] | "\(.author.username): \(.text)"'
```

- Times are in UTC. Texts are as their authors wrote them. Mind that
  when you print them: the text for people shows control characters as
  `\u001b` or the like, while `jq -r` sends them to your terminal.
- Hints on standard error, such as how to continue a list, are left out,
  as the JSON has them as fields.
- `newest` on the first page of `notifications` is the value for
  `mark-read --seen`.
- With `--generate-password`, the JSON has the new password. Don't log
  it.
- If a token could not be revoked on its server, the command succeeds
  all the same. `account set-key` says so in `oldKeyRevoked`,
  `account remove` in `keyRevoked`, and `user delete` lists the accounts
  in `unrevokedAccounts`.
- `follow` and `unfollow` have `"profile": null` if it could not be read
  afterwards. The change was made.

## Long lists

A list comes in pages of at most `--limit` entries. In JSON, `next` is
the value for `--after`, and null at the end:

```sh
after=
while :; do
    page=$(mikao timeline home --json --limit 100 ${after:+--after "$after"} \
        --account alice@misskey.example) || exit
    printf '%s\n' "$page" | jq -r '.items[].id'
    after=$(printf '%s\n' "$page" | jq -r '.next // empty')
    [ -n "$after" ] || break
done
```

Go on until `next` is null. A page can be empty before that, as when a
filter hides all that is on it. For the replies that `note show` prints,
the value is in `.replies.next`.

For what is new since the last time, timelines and `profile notes` have
`newer`, which is the value for `--since`. Keep it, and ask until it
stays the same:

```sh
since=$(cat last-seen)
while :; do
    page=$(mikao timeline home --json --limit 100 --since "$since" \
        --account alice@misskey.example) || exit
    printf '%s\n' "$page" | jq -r '.items | reverse | .[].id'
    newer=$(printf '%s\n' "$page" | jq -r '.newer // empty')
    [ -n "$newer" ] && [ "$newer" != "$since" ] || break
    since=$newer
    printf '%s\n' "$since" >last-seen
done
```

`last-seen` must have the ID of a note at first, such as `newer` of a
timeline without `--since`.

## Exit codes

| Code | Meaning |
|------|---------|
| 0    | Done. Ctrl-C during `--follow` counts as done. |
| 1    | Failure, such as a database or a server that cannot be reached. |
| 2    | The command line, or a value in it or in the input, is not valid. |
| 3    | What the command names does not exist. |
| 4    | Refused: not allowed, a name that is taken, the last superadmin, a limit or a missing permission on a server, something that is not possible yet with the account, or a question not answered with yes. Nothing was changed, but files that were uploaded for a note stay on the server. |
| 5    | A server gave no clear answer. It may have been done or not. |
| 6    | Done, but the result could not be printed, as on a full disk. |
| 7    | Done with some of several accounts, and surely not with the others. Only for `crosspost`. |
| 130  | Interrupted. A change may have been made. |

Docker has codes of its own. It also ends with 1 if mikao is not
running, and with 137 if the container is stopped during a command.

### Posting once

**Nothing keeps a note from being posted twice if you run a command
twice.** This holds for `note post`, `reply`, `quote` and `renote`, for
`crosspost post`, and for `schedule post`, `reply` and `quote`, which
schedule it twice.

| Code                     | Was it posted? | Run it again?                |
|--------------------------|----------------|------------------------------|
| 0, 6                     | yes            | no                           |
| 2, 3, 4                  | no             | yes, once the reason is gone |
| 7                        | by some accounts | yes, but only for the accounts that standard error names |
| 1, 5, 130 and all others | perhaps        | only after you have looked   |

The code 1 is among them although it mostly means that nothing was
posted, since it stands for whatever nobody has thought of. As for 130:
if a script is interrupted, the command it has begun goes on in the
container.

```sh
result=$(mikao note post - --json --account alice@misskey.example <report.txt)
code=$?
case $code in
0) printf '%s\n' "$result" | jq -r .id ;;
2|3|4) echo "not posted" >&2 ;;
6) echo "posted, but the result is lost" >&2 ;;
*) echo "look for the note before you post it again" >&2 ;;
esac
exit "$code"
```

With several accounts, the result of `crosspost post` has what became of
each. This prints those with which one can try again:

```sh
mikao crosspost post "Hello" --json --account alice@misskey.example \
    --account news@another.example |
    jq -r '.results[] | select(.outcome == "refused" or .outcome == "not_sent") | .account'
```

After 2, 3 and 4 there is no result, as nothing was posted with any
account. After 5, look at the accounts that are `unknown` or `sending`.

To look, wait a minute, as a slow server can still post the note after
the command has ended. Then print the latest notes of the account.
Without `--replies`, those that reply to others are missing:

```sh
mikao profile notes alice --replies --limit 10 --account alice@misskey.example
```

For the commands of `schedule`, look at `mikao schedule list` instead.

### Repeating other commands

- What only reads can be repeated after any error.
- `follow`, `unfollow`, `note react`, `note unreact`, `account check`,
  `settings set` and the like lead to the same state however often they
  run.
- `notifications mark-read` also marks what has arrived since, unless
  you give it `--seen`.
- After `schedule resolve` with `not-posted`, and after
  `schedule retry`, look at the state with `schedule show` first: they
  send the note.
- `note delete` ends with 3 if the note is gone already, and `note vote`
  with 4 if the account has voted.
- `user create` ends with 4 if the first try has made the user. If you
  have missed the generated password, use `user reset-password`.
- After 4 because of a limit, the message says when to try again, if the
  server has told it. Don't repeat in a tight loop: refused calls can
  count as well.

## Following

`timeline` and `notifications` print each new entry as one line with
`--follow --json`. Run this in a
[container of its own](README.md#in-a-container-of-its-own), with a
name:

```sh
cd /srv/mikao || exit
docker compose run --rm --no-deps -T --name mikao-follow \
    -e MIKAO_OPERATOR="$USER" \
    cli timeline home --follow --json --account alice@misskey.example |
while read -r note; do
    printf '%s\n' "$note" | jq -r '"\(.author.username): \(.text)"'
done
```

`docker stop mikao-follow` ends it, with the exit code 0.

Don't use `docker compose exec -T` for this, nor the function `mikao`
with its output in a pipe. When such a script ends, the command goes on
in the container without anybody to read it, and the account keeps
looking online. If that has happened, `docker compose top mikao` shows
it, and `docker compose restart mikao` ends it.

- It connects again by itself. It ends with an error when the account
  cannot be used any more, such as when its token was revoked. The
  example hides its exit code, as a pipeline has that of the loop; in
  bash, `set -o pipefail` changes this.
- Standard error says if too much has arrived in the meantime and some
  entries are left out.
- To go on where you stopped, keep the `id` of the last note and begin
  with `--since <id>`. `notifications` has no such option.
