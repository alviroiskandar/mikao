# note-actions

Add posting, replying, renoting, quoting, deleting, reacting and voting,
with attachments and visibility.

## Why

Reading alone is not a client.

## Scope

- Composer, emoji picker, upload streamed through mikao, commands.

## Design notes

- Drafts belong into `accountStorage`. It is not cleared at the logout, so
  decide whether that should delete them: others may use the browser.
- The composer shows its account. A write with unknown outcome is
  reported, not retried.
- Upload the token in the header; Misskey expects form tokens before the
  file.
- Profiles are cached and count notes: call `changed` on the account from
  `useConnection` after posting, renoting and deleting; design.md
  section 5. Its `server` has the limits on the length of a note and the
  size of a file.
- Taking back a renote deletes the renote itself. Misskey's
  `notes/unrenote` would delete the account's quotes of the note too.

- The buttons for a note belong into `web/src/notes/NoteActions.tsx`,
  which is empty. Every page shows it for each note. `useReportNote` tells
  the page what became of a note.
- What a note action answers goes through `complete` in the service and
  `api.NewNote`, like all notes.

## Depends on

Nothing.

## Done when

- Integration tests of each action, and browser test of a reply with an
  attachment.
