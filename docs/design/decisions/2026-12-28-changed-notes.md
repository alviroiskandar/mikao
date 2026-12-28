# 2026-12-28: a note that has changed is read again

When Misskey tells that somebody has reacted to a note or voted in its poll,
mikao reads the note again and sends it to the pages that show it.

The message has only the difference: one more of this reaction, by that
user. To count along, one has to know whether the numbers on the page have
it already. The page was loaded before mikao began to listen, the reader's
own reaction shows before the server has it, and what the server answers to
that may contain reactions of others whose messages are still on their way.
A number that is wrong once stays wrong until the page is loaded again.

The price is a call for a change. Changes within 2.5 seconds are read
together, a note at most every 10 seconds, and a connection one note a
second. So a popular note causes six calls a minute, however many react and
however many tabs show it. The number shows a few seconds late.

Rejected:

- Counting along, as Misskey's own client does. It costs nothing, but goes
  wrong as above.
- Counting along and reading again from time to time. It has the cost of
  the one and, in between, the errors of the other.
