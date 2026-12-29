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

/**
 * Whether a notification arrived after another one. The ids of Misskey are in
 * the order of the alphabet. Those of Mastodon are numbers, which get longer.
 */
function isAfter(id: string, other: string): boolean {
  const areNumbers = /^\d+$/.test(id) && /^\d+$/.test(other);
  return areNumbers && id.length !== other.length
    ? id.length > other.length
    : id > other;
}

/**
 * Adds all that followed the one asked for, which list.newest was. Others
 * can have arrived since, one by one. Those that the page has too take
 * their place, as it may have grouped them.
 */
export function withNewer(
  list: NotificationList,
  { items, next, newest }: Omit<NotificationPage, "unread" | "followRequests">,
  asked: string | null,
): NotificationList {
  const before = list.items.filter(
    ({ id }) => asked !== null && !isAfter(id, asked),
  );
  const after = list.items
    .slice(0, list.items.length - before.length)
    .filter(({ id }) => newest === null || isAfter(id, newest));
  return {
    ...list,
    items: [...after, ...items, ...before],
    // An empty list does not know what precedes those it gets.
    older: list.items.length === 0 ? next : list.older,
    newest: after.length > 0 ? list.newest : (newest ?? list.newest),
  };
}

/** Adds some that have just arrived, the oldest first. */
export function withArrived(
  list: NotificationList,
  arrived: Notification[],
): NotificationList {
  const { newest } = list;
  const fresh = arrived
    .filter(({ id }) => newest === null || isAfter(id, newest))
    .reverse();
  if (fresh.length === 0) return list;
  return {
    ...list,
    items: [...fresh, ...list.items],
    newest: fresh[0]?.id ?? newest,
    unread: true,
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
