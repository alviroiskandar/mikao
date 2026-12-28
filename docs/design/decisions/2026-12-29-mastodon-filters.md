# 2026-12-29: what filters of a Mastodon account do in mikao

Mastodon tells with each post which filters of the account it matches, and
leaves it to its clients to obey them. A filter hides posts, warns of them, or
covers their files.

- **Warn**: a line names the filter in place of the post and its author. A
  button shows the post.
- **Hide**, in lists: the post is left out before it leaves the service.
- **Hide**, in a thread: the post is left out too, unless a reply to it shows.
  Then a line names the filter in its place, with a link to its own page, and
  nothing else of it is in the page or in JSON. The same line stands where a
  visible post replies to it or quotes it.
- The post whose page one opens is only covered, whatever the filter does.
  Whoever opens it has asked for it.
- **Blur** counts as sensitive files. An action that mikao does not know
  counts as a warning.

As in Mastodon's own client, one's own posts are not filtered, and a filter
holds only for the places that it names.

Rejected:

- Leaving hidden posts out of threads altogether. The replies to them would be
  lost, or seem to answer somebody else.
- A line for each hidden post in lists as well. Who chose "hide completely" in
  Mastodon does not want to hear of them. A page can be short or empty for that
  reason, and the list still goes on.
- Sending hidden posts to the browser and leaving them out there. Commands and
  `--json` would show them.
