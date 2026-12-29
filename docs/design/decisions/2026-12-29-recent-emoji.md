# 2026-12-29: recent emoji are kept in mikao, for each account

The picker begins with the last 30 emoji that were used, in reactions and in
texts. mikao keeps them in its database, one list for each connection. So a
phone and a computer show the same, and a logout does not lose them.

`React` remembers its emoji by itself, also on the command line. That an emoji
was put into a text is told by the page, since most emoji of a text are typed.
No command shows the list, as it serves only to choose from in the picker.
A like is not remembered where a note accepts nothing else.

Rejected:

- In the browser. A logout removes all that is kept for accounts, and asks
  first if there is anything, so it would ask nearly always. Each device would
  have a list of its own.
- One list for all accounts of a user. Custom emoji exist on one server, so
  those of the others would take up places that cannot be shown.

Cost: a table with a row for each connection, and a write for each emoji. The
database now knows which emoji somebody uses.
