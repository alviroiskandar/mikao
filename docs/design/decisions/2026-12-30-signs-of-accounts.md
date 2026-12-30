# 2026-12-30: accounts that post together are one list of closed rows

Whoever posts with several accounts saw two lists: one to choose from, and one
with everything that is to be said of each. The second one was long before
anything was wrong. Now there is one list. A row has the photo and the names of
an account, and opens for its own text and all details.

What is wrong must not be hidden by that:

- A closed row has a sign with the most serious thing in two or three words, and
  how many more there are. A screen reader gets all of them.
- If the whole list is closed, it shows the photos of the chosen accounts and how
  many of them have something to say. The sentence beside the button says it, too.
- A row opens by itself if its author has to decide something, which is so if
  nobody knows whether the account has posted.

The words of a sign come from where the problem is found, next to the sentence.
Cutting up sentences for people would break with the next change of their words.

A text that is too long keeps all from posting, as that is certain. What the
servers have said a moment ago may be out of date, so it warns only: mikao checks
again before it sends anything.

The account of the page always posts, so it has no box to uncheck. It is in the
list only if there is something to say.

Rejected:

- Opening every row that has a problem. With ten accounts that is the old list.
- Changing `hints` of the API into objects. Pages that are open while mikao is
  updated could not read them. `signs` stands beside it.
