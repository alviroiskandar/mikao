import { useEffect, useRef } from "react";

import { useNavigate } from "../Link";
import { isFollowing, useScroller } from "../position";
import type { Newest } from "./useNewest";

/** The time before a list may be loaded anew again, in milliseconds. */
const pause = 60_000;

/**
 * Loads the newest part if more has come than a list adds by itself, while the
 * reader is at the top: whoever waits there for what is new misses nothing that
 * they were reading.
 */
export function useFollowTop(state: Newest) {
  const { reload } = useNavigate();
  const scroller = useScroller();
  const last = useRef(Number.NEGATIVE_INFINITY);
  const now = useRef(reload);
  useEffect(() => {
    now.current = reload;
  });
  useEffect(() => {
    if (state !== "behind" || !isFollowing(scroller.current)) return;
    if (performance.now() - last.current < pause) return;
    last.current = performance.now();
    now.current();
  }, [state, scroller]);
}
