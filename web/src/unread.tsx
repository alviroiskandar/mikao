import { createContext, useContext, useEffect, useRef, useState } from "react";

import { ApiError, send } from "./api";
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
  /** Tells what is newer than what was asked for before. */
  report: (id: string, now: Partial<Waiting>) => void;
}

export const UnreadContext = createContext<Unread>({
  counts: {},
  report: () => {},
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
 * servers. The stream tells the numbers of the account whose page is shown,
 * and those are not asked for as long as it does.
 */
export function useUnreadCounts(
  { user, account, accounts }: View,
  asks: boolean,
  stream: Stream,
): Unread {
  const [counts, setCounts] = useState<Counts>({});
  // When each number was reported. What was asked for before is older.
  const reported = useRef(new Map<string, number>());
  /** The account whose numbers the stream tells. */
  const [streamed, setStreamed] = useState<string | null>(null);
  const isStreamed = useRef(streamed);
  // What a stream tells replaces an old number at once. Without one, it would
  // stay for a minute.
  const withoutStream = useRef<string[]>([]);
  useEffect(() => {
    withoutStream.current = accounts
      .filter(({ can }) => !can.live)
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
        id !== streamed,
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
        if (ended) return;
        const wasReported = (id: string) => {
          const age = withoutStream.current.includes(id) ? keptByMikao : 0;
          const at = reported.current.get(id);
          return at !== undefined && at > now - age;
        };
        const found = answer.accounts.flatMap(
          ({ id, unread, followRequests }) =>
            unread === null ||
            // It may be older than what the stream has told.
            id === isStreamed.current ||
            wasReported(id)
              ? []
              : [
                  [
                    id,
                    { unread, followRequests: followRequests === true },
                  ] as const,
                ],
        );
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

  const [report] = useState(() => (id: string, now: Partial<Waiting>) => {
    reported.current.set(id, performance.now());
    setCounts((known) => ({
      ...known,
      [id]: { ...(known[id] ?? nothing), ...now },
    }));
  });
  const shown = account?.id ?? null;
  useEffect(() => {
    if (shown === null) return;
    const tell = (id: string | null) => {
      isStreamed.current = id;
      setStreamed(id);
    };
    const unlisten = stream.listen(({ type, unread, followRequests }) => {
      if (type === "down") tell(null);
      if (type !== "unread" || unread === null) return;
      tell(shown);
      report(shown, { unread, followRequests: followRequests === true });
    });
    return () => {
      unlisten();
      tell(null);
    };
  }, [stream, shown, report]);
  return { counts, report };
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
