# notifications

Add the notifications page, the unread mark and `mikao notifications`.

## Why

Users need to see replies, reactions and follows.

## Scope

- Grouped notifications, marking as read, unread count per account in
  the switcher.

## Design notes

- `markAsRead` defaults to true in Misskey and must be sent as false.

- The notes and users in notifications go through one `completion`, so
  that the emoji of all are looked up at once.
- `NoteItem` shows a note with its buttons.
- A line in `web/src/AccountNavigation.tsx` adds the page to the
  navigation of the account.

## Depends on

Nothing.

## Done when

- Test shows that loading in the background marks nothing as read.
