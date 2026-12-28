import type {
  Notification,
  NotificationPage,
  Notifications,
} from "../pagedata.gen";

/**
 * The notifications on a page, the newest first and without gaps. They
 * enter it with withNewer and withOlder only.
 */
export interface NotificationList {
  /** What the page was loaded with. */
  data: Notifications;
  items: Notification[];
  /** Asks for those after the last one; null if there are none. */
  older: string | null;
  /** The id of the newest one; null without any. */
  newest: string | null;
  /** Whether some may be unread that only this page can mark. */
  unread: boolean;
}

export const listOf = (data: Notifications): NotificationList => ({
  data,
  items: data.notifications.items,
  older: data.notifications.next,
  newest: data.notifications.newest,
  // If the number is not known, there may be some.
  unread: data.first && data.notifications.unread !== 0,
});

/** Adds those that followed the newest one. */
export function withNewer(
  list: NotificationList,
  { items, next, newest }: NotificationPage,
): NotificationList {
  const known = new Set(list.items.map(({ id }) => id));
  return {
    ...list,
    items: [...items.filter(({ id }) => !known.has(id)), ...list.items],
    // An empty list does not know what precedes those it gets.
    older: list.items.length === 0 ? next : list.older,
    newest: newest ?? list.newest,
  };
}

/** Adds those that precede the one asked for, which list.older was. */
export function withOlder(
  list: NotificationList,
  { items, next }: NotificationPage,
  asked: string,
): NotificationList {
  if (list.older !== asked) return list;
  return { ...list, items: [...list.items, ...items], older: next };
}
