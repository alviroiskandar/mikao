import { useEffect, useRef, useState } from "react";

import { Stream } from "../live/stream";
import type { Account } from "../pagedata.gen";
import { useUnread } from "../unread";

/**
 * How many accounts are live in a tab. A user may have 20 streams, so that
 * leaves room for a second tab.
 */
export const maxLive = 8;

/**
 * Chooses which accounts are live if there are too many: those on the screen,
 * then those that are live already, then the first.
 */
export function chooseLive(
  wanted: string[],
  onScreen: ReadonlySet<string>,
  live: ReadonlySet<string>,
  max = maxLive,
): string[] {
  const rank = (id: string) => (onScreen.has(id) ? 0 : live.has(id) ? 1 : 2);
  return [...new Set(wanted)]
    .sort((a, b) => rank(a) - rank(b))
    .slice(0, max)
    .sort();
}

/**
 * Holds one stream for each of some accounts, which all of its columns share.
 * They go on while others are added and removed.
 */
export function useStreams(
  accounts: Account[],
  wanted: string[],
  onScreen: ReadonlySet<string>,
): ReadonlyMap<string, Stream> {
  const [streams, setStreams] = useState<ReadonlyMap<string, Stream>>(
    new Map(),
  );
  const { hear } = useUnread();
  const open = useRef(new Map<string, { stream: Stream; end: () => void }>());
  const chosen = chooseLive(wanted, onScreen, new Set(streams.keys())).join();

  useEffect(() => {
    const now = chosen === "" ? [] : chosen.split(",");
    let changed = false;
    for (const [id, { end }] of open.current) {
      if (now.includes(id)) continue;
      end();
      open.current.delete(id);
      changed = true;
    }
    for (const id of now) {
      const account = accounts.find((account) => account.id === id);
      if (open.current.has(id) || account === undefined) continue;
      const stream = new Stream();
      const unhear = hear(id, stream);
      stream.connect(account);
      open.current.set(id, {
        stream,
        end() {
          stream.disconnect();
          unhear();
        },
      });
      changed = true;
    }
    if (changed) {
      setStreams(
        new Map([...open.current].map(([id, { stream }]) => [id, stream])),
      );
    }
  }, [chosen, accounts, hear]);

  useEffect(() => {
    const all = open.current;
    return () => {
      for (const { end } of all.values()) end();
      all.clear();
    };
  }, []);
  return streams;
}
