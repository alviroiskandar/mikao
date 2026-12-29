# 2026-12-29: links open inside their column

In advanced mode, a note or a profile opens in the column where one clicked it.
The column gets a button to go back. The address of the document stays
`/columns`, and the state of the history has the path of what each column shows.

- Whoever follows several accounts wants to keep seeing the others.
- The account cannot change by a click: links to anything but pages of the
  column's account leave the columns.
- The browser's own button goes back in the column where one went on last, and
  loading the document again keeps all of them.

Rejected:

- Opening the page in place of all columns. Each click would lose what the
  others show, and the way back would load them all again.
- A further column beside it. It shifts the others with every click, and
  needs rules for when it goes away.
- The paths of all columns in the address. It would name accounts and users in
  a long URL that means nothing to anybody else, as the layout is the
  reader's own.

Cost: the address does not say what a column shows. "Open as a page" in the menu
of the column leads to the address of its page, and so does opening a link in a
new tab.
