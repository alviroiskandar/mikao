import { isAfter } from "../ids";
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

/** Those of which a page puts several into one, so that it lacks their ids. */
const isGrouped = ({ type }: Notification) =>
  type === "reaction" || type === "renote";

/**
 * Adds some that have just arrived. A server can work on several at once, so one
 * can come after another that has a later id.
 */
export function withArrived(
  list: NotificationList,
  arrived: Notification[],
): NotificationList {
  const { newest } = list;
  const known = new Set(list.items.map(({ id }) => id));
  const oldest = list.items.at(-1)?.id ?? newest;
  const fresh = arrived.filter(
    (item) =>
      newest === null ||
      isAfter(item.id, newest) ||
      (!isGrouped(item) &&
        !known.has(item.id) &&
        oldest !== null &&
        isAfter(item.id, oldest)),
  );
  if (fresh.length === 0) return list;
  const items = [...fresh, ...list.items].sort((a, b) =>
    a.id === b.id ? 0 : isAfter(a.id, b.id) ? -1 : 1,
  );
  return { ...list, items, newest: items[0]?.id ?? newest, unread: true };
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
