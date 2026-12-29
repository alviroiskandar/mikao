# 2026-12-29: a key for each account, and no record of a cross post

Several accounts that post the same note have a key each, and a row in
`submissions` each. Nothing joins these rows. The browser keeps the keys in
the draft, and asks for all accounts again with the same ones.

So what holds for one account holds for each of them, by the same code: it
posts once, also after a lost answer or a killed process, and an unknown
outcome is never repeated by itself. An account that was asked to post a draft
alone keeps its key when others are added to the draft, so it does not post
again.

What it cannot do: if mikao is killed before it has asked all servers, the rest
is not posted until the author tries again. They see which accounts have
posted, and one click sends the rest.

Rejected:

- A table of cross posts, whose rows a worker sends. It would also go on after
  a restart. But the author waits for the outcome anyway, texts would have to
  be stored that so far are not, and a note could appear minutes later, when
  nobody expects it. Whoever wants that can schedule it.
- One request of the browser for each account, without an operation for all. A
  closed tab would stop in the middle, and nothing could check all accounts
  before the first one posts.
- One key for the whole. The outcome differs between accounts, and trying
  again must reach only some of them.
