# 2026-12-29: one text for all accounts, unless it means something else

The accounts share a text, and each can have one of its own in its place. If the
accounts are on several servers, a shared text that names a user without the
server is refused, such as `@bob`.

`@bob` is somebody else on each server. That person would be notified and,
which is worse, could read a note that is for followers only. mikao cannot know
who was meant. `@bob@misskey.example` means the same user everywhere.

It counts as a name what one of the supported servers takes for one. So a text
about something else that begins with `@` can be refused as well. Its author then
gives an account a text of its own, or leaves the sign out.

Custom emoji that a server does not have are only pointed out. Their names show
as text, which harms nobody.

Rejected:

- Adding the server by itself. That changes the text without its author, and
  guesses which of the accounts they had in mind.
- Asking for confirmation. Whoever confirms without reading exposes a note to a
  stranger, and the name is quickly completed.
- Only shared texts. Servers allow different lengths, and a text cut to the
  shortest limit is often not what one wants.
