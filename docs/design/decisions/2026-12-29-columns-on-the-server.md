# 2026-12-29: the server keeps how columns are arranged

The columns of advanced mode, with their order, widths and accounts, are
stored for each user in PostgreSQL. All devices of a user have the same ones.

- Arranging ten columns is work that nobody wants to do again on every
  device, or after a logout.
- The server knows the widths before it renders the page, so nothing jumps
  when the script takes over.
- Nothing of it is in the browser. It names accounts, and others may use the
  browser after a logout.

Each change names the version that it is based on, and is refused if there is
another one. The page then makes its change to the new version. Of two tabs that
arrange columns at once, none undoes what the other one has done.

Rejected:

- `localStorage`, like drafts. A logout would have to delete it, and the page
  would first appear without columns. It would need no migration.
- A row for each column. No query needs one alone, every move changes the
  places of others, and a kind of column with other fields would need another
  migration.
- The last change wins. A tab that was left open for days would bring back
  what it knows.

Cost: a small screen has the columns of the large one. It shows them one at a
time. The command line cannot arrange them, as it has no columns.
