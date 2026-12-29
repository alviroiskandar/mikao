import { useCallback, useEffect, useRef, useState } from "react";

import { ApiError } from "../api";
import type { StreamMessage, TimelineName } from "../pagedata.gen";
import { useStream } from "./context";

export const pace = {
  /**
   * How long to wait before asking for what came before the stream was
   * live: the server may still be putting the last ones into its lists. The
   * actual time is random, up to twice as much.
   */
  settle: 1_000,
  /** After that time, a server surely has a note in its lists. */
  lag: 5_000,
  /** The time before asking again after a failure. */
  retry: 15_000,
  /** How long the stream may take before the reader is offered to ask. */
  patience: 5_000,
  /** What arrives in this time is shown together. */
  together: 250,
};

/** How many parts are loaded after a gap. */
const maxParts = 3;
/** How many wait until a gap is closed. */
const maxWaiting = 200;

interface Options<T> {
  /** Whether the list may get new ones at all. */
  on: boolean;
  /** The timeline that the list shows, or null for notifications. */
  timeline: TimelineName | null;
  /** Everything begins anew with other data. */
  data: unknown;
  /** Returns what a message brings for the list, if anything. */
  pick: (message: StreamMessage) => T | null;
  idOf: (item: T) => string;
  /**
   * Asks for what follows the list and adds it. Returns the ids, or whether
   * that was all, or that there is no room for them.
   */
  loadNewer: () => Promise<string[] | "all" | "no room">;
  /**
   * Adds what has arrived. Returns false if there is no room for it. caughtUp
   * says that the list has just been given all before.
   */
  add: (items: T[], caughtUp: boolean) => boolean;
  /** Is called right before the state changes. */
  beforeChange: () => void;
}

/**
 * waiting: there is no stream. live: the list gets all that is new. behind:
 * there is more than the list takes by itself, so it gets nothing until
 * resume is called.
 */
export type Newest = "waiting" | "live" | "behind";

/**
 * Adds to a list what is new, in order, without gaps and without doubles.
 * Whenever the stream begins, it first loads what the list has missed.
 */
export function useNewest<T>(options: Options<T>) {
  const { on, timeline, data } = options;
  const stream = useStream();
  const [state, setState] = useState<Newest>("waiting");
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });
  const start = useRef(() => {});

  // biome-ignore lint/correctness/useExhaustiveDependencies: data, see above
  useEffect(() => {
    if (!on) return;
    let ended = false;
    /** Counts the attempts to catch up; only the last one goes on. */
    let run = 0;
    let current: Newest = "waiting";
    let arrived: T[] = [];
    let timer: ReturnType<typeof setTimeout> | undefined;

    function become(now: Newest) {
      if (now === current) return;
      latest.current.beforeChange();
      current = now;
      setState(now);
    }
    function stop(now: Newest) {
      run++;
      arrived = [];
      clearTimeout(timer);
      timer = undefined;
      become(now);
    }
    function flush(caughtUp = false) {
      timer = undefined;
      const items = arrived;
      arrived = [];
      if (items.length > 0 && !latest.current.add(items, caughtUp)) {
        stop("behind");
      }
    }

    async function catchUp() {
      stop("waiting");
      const mine = run;
      const isOver = () => ended || mine !== run;
      await sleep(pace.settle * (1 + Math.random()));
      for (let part = 1; !isOver(); part++) {
        if (part > maxParts) {
          stop("behind");
          return;
        }
        let ids: string[] | "all" | "no room";
        try {
          ids = await latest.current.loadNewer();
        } catch (error) {
          if (!(error instanceof ApiError)) throw error;
          if (error.code === "not_logged_in") return;
          part--;
          await sleep(pace.retry * (1 + Math.random()));
          continue;
        }
        if (isOver()) return;
        if (ids === "no room") {
          stop("behind");
          return;
        }
        const { idOf } = latest.current;
        const waiting = new Set(arrived.map(idOf));
        // What is loaded reaches what has arrived, or the end.
        if (
          ids === "all" ||
          ids.length === 0 ||
          ids.some((id) => waiting.has(id))
        ) {
          become("live");
          flush(true);
          return;
        }
      }
    }
    const begin = () => void catchUp();
    start.current = () => {
      if (stream.isLive(timeline)) begin();
    };

    const unlisten = stream.listen((message) => {
      if (message.type === "down") {
        stop("waiting");
      } else if (message.type === "live") {
        if (message.timeline === timeline) begin();
      } else {
        const item = latest.current.pick(message);
        if (item === null) return;
        arrived.push(item);
        if (current === "live")
          timer ??= setTimeout(() => flush(), pace.together);
        // While the list is behind, or nothing answers.
        else if (arrived.length > maxWaiting) arrived.shift();
      }
    });
    const unfollow = timeline === null ? () => {} : stream.follow(timeline);
    start.current();
    return () => {
      ended = true;
      clearTimeout(timer);
      setState("waiting");
      start.current = () => {};
      unlisten();
      unfollow();
    };
  }, [stream, on, timeline, data]);

  const resume = useCallback(() => start.current(), []);
  return { state: on ? state : "waiting", resume };
}

/**
 * Whether something has been so for longer than it should be. beforeChange is
 * called right before the answer changes.
 */
export function useLasting(
  is: boolean,
  time: number,
  beforeChange: () => void,
): boolean {
  const [lasts, setLasts] = useState(false);
  const before = useRef(beforeChange);
  useEffect(() => {
    before.current = beforeChange;
  });
  useEffect(() => {
    if (!is) return;
    let done = false;
    const timer = setTimeout(() => {
      done = true;
      before.current();
      setLasts(true);
    }, time);
    return () => {
      clearTimeout(timer);
      if (!done) return;
      before.current();
      setLasts(false);
    };
  }, [is, time]);
  return lasts;
}

const sleep = (time: number) => new Promise((done) => setTimeout(done, time));
