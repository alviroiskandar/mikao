# 2026-12-29: pages stay in memory, and catch up by themselves

Going from one timeline to another and back loaded both again, each time after
half a second or more, and lost one's place. Only going back in the history
showed a page as it was, and then nothing new came until one asked.

A page of an account now stays in the memory of the document. It shows at once
when the reader goes there again, by whatever way, and is loaded again while it
shows. This replaces the [first decision](2026-12-28-going-back.md) on pages in
memory; its reasons against other places to keep them still hold.

**The page itself is asked for, not only what is new.** One request brings new
notes, reactions and votes since, what was deleted, the numbers around the page,
and whether the reader may still see it. Asking with `since` alone would
leave old notes wrong. It costs the server as much as loading the page did
before; going back in the history, which was free, now costs that too.

**A page may show before mikao has confirmed the session**, or there would
be a pause again. What makes that safe is that the browser itself knows of every
logout and login in it, and that a page that shows hears from mikao at least once a
minute. What remains is a session that ends elsewhere, for example by an
administrator. If the document last heard of it up to 105 seconds ago (75, and 30
that a stream may lag behind), another page can show for as long as the
confirmation takes. The page that was open at the time could be seen
all along.

If mikao cannot be reached for the confirmation, the page stays until it can,
however long that takes, like every page that is open when the network goes. No
other page shows once the proof is older than 75 seconds. Taking the page away
would be safer, but on a train it would do so all the time.

**What one changes makes pages wrong**, and they go at once, rather than being
corrected in place. That is less work to get right, and the next look
loads them like before. Only changes of notes are applied to kept pages, as
reacting to notes must not cost one's place in the timeline.

Rejected:

- Staying subscribed to the timelines that do not show. The server would send
  all of them, and mikao would ask for each note that replies to another one,
  for nobody. What was missed would still have to be asked for after a while in the
  background.
- Keeping changed notes up to date in the background, for the same reason. The
  streams also allow only so many notes.
- Loading all parts of a long list again. Only what comes onto the screen is.
- Storage of the browser, as before.
