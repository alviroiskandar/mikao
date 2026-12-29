import { sendAs } from "../api";
import type { Account, RecentEmojis } from "../pagedata.gen";
import { plainEmoji } from "./choices";

/** mikao keeps as many. */
const max = 30;

/**
 * The emoji that were last used with each account, for as long as the
 * document lives. They are asked for when a picker opens.
 */
const lists = new Map<string, Promise<string[]>>();

/** Returns none if mikao does not answer: the picker is of use without. */
export function recentEmojis(account: Account): Promise<string[]> {
  const known = lists.get(account.id);
  if (known) return known;
  const asked = sendAs<RecentEmojis>(account, "GET", "/recent-emojis").then(
    ({ items }) => items,
    () => {
      lists.delete(account.id);
      return [];
    },
  );
  lists.set(account.id, asked);
  return asked;
}

/** Puts an emoji first that mikao has heard of, as after a reaction. */
export function noticeUsed({ id }: Account, emoji: string) {
  const list = lists.get(id);
  if (list === undefined) return;
  const used = plainEmoji(emoji);
  const now = list.then((emojis) =>
    [used, ...emojis.filter((other) => other !== used)].slice(0, max),
  );
  lists.set(id, now);
}

/** Tells mikao that an emoji was put into a text. */
export function reportUsed(account: Account, emoji: string) {
  noticeUsed(account, emoji);
  // If that fails, the list only lacks one.
  sendAs(account, "POST", "/recent-emojis", { emoji }).catch(() => {});
}
