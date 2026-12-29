# 2026-12-29: reacting with the own server's emoji of the same name

A click on a reaction adds the same one. Misskey accepts custom emoji of its
own server only and takes a heart for all others. If the account's server has a
custom emoji of the same name, a click on one of another server reacts with
that one. Emoji of the same name are mostly copies of each other.

The picture can still be another one, and the new reaction stands beside the
one that was clicked. The button says that it is that of one's own server.

Whether the server has it is known without another call, as the names of all its
emoji are in memory for showing notes. If they are not there in time, the
reaction is only shown.

Rejected:

- Offering only reactions from the same server. It is never wrong, but most
  reactions to notes from elsewhere could not be clicked.
- Finding out in the browser. It would need the list of all emoji, which can be
  megabytes, on every page.
- Sending it and seeing what comes. The heart would replace an earlier
  reaction.
