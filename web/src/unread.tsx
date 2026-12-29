import { createContext, useContext, useEffect, useRef, useState } from "react";

import { ApiError, send } from "./api";
import { tell } from "./happened";
import type { Stream } from "./live/stream";
import type { Account, UnreadCounts, View } from "./pagedata.gen";

interface Waiting {
  /** How many notifications are unread. */
  unread: number;
  /** Whether somebody waits for an answer to a follow request. */
  followRequests: boolean;
}

/** What waits for the reader, by the id of the account. */
type Counts = Readonly<Record<string, Waiting>>;

const nothing: Waiting = { unread: 0, followRequests: false };

interface Unread {
  counts: Counts;
  /**
   * Tells what is newer than what was asked for before. If it was itself asked
   * for at a certain time, it does not replace what was told since.
   */
  report: (id: string, now: Partial<Waiting>, askedAt?: number | null) => void;
  /**
   * Has the stream of an account tell its numbers, which are not asked for as
   * long as it does. Returns the end of that.
   */
  hear: (id: string, stream: Stream) => () => void;
}

export const UnreadContext = createContext<Unread>({
  counts: {},
  report: () => {},
  hear: () => () => {},
});
export const useUnread = () => useContext(UnreadContext);

/** How long a number may be old before mikao is asked again. */
const lifetime = 60_000;
/** How old an answer of mikao may be; internal/service/notifications.go. */
const keptByMikao = 50_000;
/** How often to look whether that is so. */
const step = 5_000;

/**
 * Asks for the numbers of all accounts at once: when a document has been
 * loaded, and then once a minute while the reader sees it, but not for
 * each page. They are no part of a view, which would have to wait for the
 * servers. Streams tell the numbers of the accounts that the page shows, and
 * those are not asked for as long as they do.
 */
export function useUnreadCounts(
  { user, account, accounts }: View,
  asks: boolean,
  stream: Stream,
): Unread {
  const [counts, setCounts] = useState<Counts>({});
  // When each number was reported. What was asked for before is older.
  const reported = useRef(new Map<string, number>());
  /** The accounts whose numbers a stream tells. */
  const [streamed, setStreamed] = useState<ReadonlySet<string>>(new Set());
  const isStreamed = useRef(streamed);
  // What a stream tells replaces an old number at once. Where it does not tell
  // what was read, the number would stay for a minute.
  const untold = useRef<string[]>([]);
  const all = useRef<string[]>([]);
  useEffect(() => {
    all.current = accounts.map(({ id }) => id);
    untold.current = accounts
      .filter(({ can }) => !can.tellsAll)
      .map(({ id }) => id);
  });
  const wanted =
    asks &&
    user !== null &&
    accounts.some(
      ({ id, state, can, lacks }) =>
        state === "active" &&
        can.notifications &&
        !lacks.includes("read:notifications") &&
        !streamed.has(id),
    );

  useEffect(() => {
    if (!wanted) return;
    let last = Number.NEGATIVE_INFINITY;
    let running = false;
    let ended = false;
    async function ask() {
      const now = performance.now();
      if (document.hidden || running || now - last < lifetime) return;
      running = true;
      last = now;
      try {
        const answer = await send<UnreadCounts>(
          "GET",
          "/me/unread-notifications",
        );
        // Somebody else would have other accounts.
        if (answer.accounts.some(({ id }) => all.current.includes(id))) {
          tell({ what: "proved", at: now });
        }
        if (ended) return;
        const wasReported = (id: string) => {
          const age = untold.current.includes(id) ? keptByMikao : 0;
          const at = reported.current.get(id);
          return at !== undefined && at > now - age;
        };
        const found = answer.accounts.flatMap(
          ({ id, unread, followRequests }) =>
            unread === null ||
            // It may be older than what the stream has told.
            isStreamed.current.has(id) ||
            wasReported(id)
              ? []
              : [
                  [
                    id,
                    { unread, followRequests: followRequests === true },
                  ] as const,
                ],
        );
        for (const [id] of found) {
          const at = reported.current.get(id) ?? 0;
          reported.current.set(id, Math.max(at, now - keptByMikao));
        }
        setCounts((known) => ({ ...known, ...Object.fromEntries(found) }));
      } catch (error) {
        // The next page tells what is wrong.
        if (!(error instanceof ApiError)) throw error;
      } finally {
        running = false;
      }
    }
    const look = () => void ask();
    look();
    const timer = setInterval(look, step);
    document.addEventListener("visibilitychange", look);
    return () => {
      ended = true;
      clearInterval(timer);
      document.removeEventListener("visibilitychange", look);
    };
  }, [wanted]);

  const [report] = useState(() => (...told: Parameters<Unread["report"]>) => {
    const [id, now, askedAt] = told;
    const at = askedAt ?? performance.now();
    if ((reported.current.get(id) ?? 0) > at) return;
    reported.current.set(id, at);
    setCounts((known) => ({
      ...known,
      [id]: { ...(known[id] ?? nothing), ...now },
    }));
  });
  const [hear] = useState(() => (id: string, stream: Stream) => {
    const tell = (is: boolean) => {
      if (isStreamed.current.has(id) === is) return;
      const now = new Set(isStreamed.current);
      if (is) now.add(id);
      else now.delete(id);
      isStreamed.current = now;
      setStreamed(now);
    };
    const unlisten = stream.listen(({ type, unread, followRequests }) => {
      if (type === "down") tell(false);
      if (type !== "unread" || unread === null) return;
      tell(true);
      report(id, { unread, followRequests: followRequests === true });
    });
    return () => {
      unlisten();
      tell(false);
    };
  });
  const shown = account?.id ?? null;
  useEffect(
    () => (shown === null ? undefined : hear(shown, stream)),
    [stream, shown, hear],
  );
  return { counts, report, hear };
}

/** How many notifications of some accounts are unread, as far as known. */
export function useUnreadOf(accounts: Account[]): number {
  const { counts } = useUnread();
  return accounts
    .filter(({ state }) => state === "active")
    .reduce((sum, { id }) => sum + (counts[id]?.unread ?? 0), 0);
}

/** Shows how many are unread, or nothing if there are none. */
export function UnreadMark({ count }: { count: number }) {
  if (count === 0) return null;
  return (
    <span className="unread">
      {count > 99 ? "99+" : count}
      <span className="visually-hidden"> unread</span>
    </span>
  );
}
