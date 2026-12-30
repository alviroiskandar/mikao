# 2026-12-30: who reacted is asked for when somebody looks

A reaction shows only a number. Resting on it shows who gave it, as in Misskey,
and a page of its own lists all users with their reactions.

A click still adds or removes a reaction. So a finger, which cannot rest on
something without a click, gets to the page through the menu of the note.

Servers tell the users only if asked, one call for each reaction of each note.
mikao asks after the pointer has rested for 0.3 seconds, and keeps the answer in
the page for half a minute as long as the number stays the same and the
account does not change its own reaction.

What a server counts and whom it names can differ. Some leave out users whom the
account mutes or blocks, and none knows all users of other servers. mikao goes by
the number for how many more there are only if the server has another part of the
list. Otherwise the page says that not everybody is named, without a number and without a
reason, as neither is known.

Rejected:

- Sending the first users along with each note. A timeline of 30 notes would take
  a hundred calls or more.
- Opening the list with a long press. Browsers have a menu of their own for that,
  and nothing shows that it exists.
- Opening it with a click, and reacting from there. Adding the reaction of others
  would take two clicks.
