# notifications

Add the notifications page, the unread mark and `mikao notifications`.

## Why

Users need to see replies, reactions and follows.

## Scope

- Grouped notifications, marking as read, unread count per account in
  the switcher.

## Design notes

- `markAsRead` defaults to true in Misskey and must be sent as false.

## Depends on

- `timelines`

## Done when

- Test shows that loading in the background marks nothing as read.
