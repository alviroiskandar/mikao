# 2026-12-29: each account has a color by its place in the list

Pages have the color of the account they belong to, so that one sees at a
glance which account is about to post. There are eight colors. An account
gets the one of its place in the list of the reader's accounts, the oldest
first.

So the first eight accounts all differ, and connecting another one changes
none. With more accounts, colors repeat. They are therefore never the only
sign: wherever there is a color, there is the address, too.

Rejected:

- A color by a hash of the address or the id. It would never change, but two
  of three accounts can already have the same.
- A color that the reader chooses. It has to be stored for each connection
  and needs a setting. It can still be added, and would then take the place of
  the one that follows from the list.
- The main color of the server or of the picture. It can be anything, also
  one that no text can be read on, and accounts on one server would be alike.

Cost: removing an account changes the colors of those that were connected
after it.
