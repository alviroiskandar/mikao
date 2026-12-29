# 2026-12-29: files are uploaded once for each account

A file belongs to the drive of one account. For a note of several accounts, the
browser or the command line uploads it to each, one after the other. The browser
does that for the other accounts when the note is sent: until then the author may
still change the choice, and each copy that is not used stays in a drive. If one
upload fails, nobody posts. It also gives the copies as long a life as possible
on servers that delete files which no note has.

It costs the time and traffic of the author for each account. If the note is
not posted in the end, a copy stays in each drive, as always. The browser has
the file only as long as the page is open: after a reload, the files have to be
chosen again.

Rejected:

- mikao takes the file once and passes it on to all servers at the same time.
  The slowest one sets the pace, or mikao has to keep the file. If one breaks
  off, the browser would have to send everything again.
- mikao fetches the file from the first account's server for the others. That is
  a new way for users to have mikao load any address, and some servers change
  pictures when they store them.
- Notes that link to the file of the first account. Servers do not take files
  of others.
