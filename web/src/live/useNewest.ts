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
  /** How often to ask for new ones while no stream tells of them. */
  look: 60_000,
  /** How often to see whether it is time for that. */
  step: 5_000,
  /** How long a stream may take to come back with a tab. */
  patience: 10_000,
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
  /** Whether a stream tells of new ones, as long as there is one. */
  streams: boolean;
  /** The timeline that the list shows, or null for notifications. */
  timeline: TimelineName | null;
  /** Everything begins anew with other data. */
  data: unknown;
  /** Whether the list is known to lack some, and has just been loaded. */
  lacksSome: () => boolean;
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
 * waiting: there is no stream, so the list is asked for new ones once a minute.
 * live: the list gets all that is new. behind: there is more than the list
 * takes by itself, so it gets nothing until resume is called.
 */
export type Newest = "waiting" | "live" | "behind";

/**
 * Adds to a list what is new, in order, without gaps and without doubles.
 * Whenever the stream begins, it first loads what the list has missed. While
 * there is none, it looks once a minute, but not in a tab in the background.
 */
export function useNewest<T>(options: Options<T>) {
  const { on, streams, timeline, data } = options;
  const stream = useStream();
  const [state, setState] = useState<Newest>("waiting");
  /** Whether it could not look for new ones the last time. */
  const [fails, setFails] = useState(false);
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
    // The list has just been loaded.
    let lookedAt = latest.current.lacksSome()
      ? Number.NEGATIVE_INFINITY
      : performance.now();
    let isLooking = false;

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

    /** Loads a part. Returns null if nothing more is to be done. */
    async function loadPart(part: number, isOver: () => boolean) {
      if (part <= maxParts) {
        const ids = await latest.current.loadNewer();
        lookedAt = performance.now();
        if (isOver()) return null;
        setFails(false);
        if (ids !== "no room") return ids;
      }
      stop("behind");
      return null;
    }

    async function catchUp() {
      stop("waiting");
      const mine = run;
      const isOver = () => ended || mine !== run;
      await sleep(pace.settle * (1 + Math.random()));
      for (let part = 1; !isOver(); part++) {
        let ids: string[] | "all" | null;
        try {
          ids = await loadPart(part, isOver);
        } catch (error) {
          if (!(error instanceof ApiError)) throw error;
          if (error.code === "not_logged_in") return;
          part--;
          await sleep(pace.retry * (1 + Math.random()));
          continue;
        }
        if (ids === null) return;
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
    /** Whether the stream tells of all that is new, or is about to. */
    const isLive = () => streams && stream.isLive(timeline);

    /** Asks for new ones if nobody tells of them and it is time. */
    async function look() {
      const now = performance.now();
      if (
        document.hidden ||
        isLooking ||
        isLive() ||
        current === "behind" ||
        now - lookedAt < pace.look
      ) {
        return;
      }
      lookedAt = now;
      isLooking = true;
      const mine = run;
      // Once the stream is live, that catches up.
      const isOver = () => ended || mine !== run;
      try {
        for (let part = 1; !isOver(); part++) {
          const ids = await loadPart(part, isOver);
          if (ids === null || ids === "all" || ids.length === 0) return;
        }
      } catch (error) {
        if (!(error instanceof ApiError)) throw error;
        // It looks again in a minute.
        if (!isOver()) setFails(true);
      } finally {
        isLooking = false;
      }
    }
    const looking = setInterval(() => void look(), pace.step);
    const show = () => {
      // The stream is most likely there in a moment, and catches up.
      if (streams) lookedAt = performance.now() - pace.look + pace.patience;
      else void look();
    };
    document.addEventListener("visibilitychange", show);

    const begin = () => void catchUp();
    start.current = () => {
      if (isLive()) begin();
      else become("waiting");
    };

    const unlisten = stream.listen((message) => {
      if (!streams) return;
      if (message.type === "down") {
        lookedAt = performance.now();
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
    const unfollow =
      streams && timeline !== null ? stream.follow(timeline) : () => {};
    start.current();
    if (!streams) void look();
    return () => {
      ended = true;
      clearTimeout(timer);
      clearInterval(looking);
      document.removeEventListener("visibilitychange", show);
      setState("waiting");
      setFails(false);
      start.current = () => {};
      unlisten();
      unfollow();
    };
  }, [stream, on, streams, timeline, data]);

  const resume = useCallback(() => start.current(), []);
  return { state: on ? state : "waiting", fails, resume };
}

const sleep = (time: number) => new Promise((done) => setTimeout(done, time));
