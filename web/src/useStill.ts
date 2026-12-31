import { useCallback, useLayoutEffect, useRef } from "react";

import {
  currentPosition,
  isAtTop,
  isFollowing,
  type Position,
  restorePosition,
  useScroller,
} from "./position";

/**
 * Returns a function to call right before a change of the page above what
 * the reader looks at. What they look at then stays where it is, unless they
 * are at the top, or go there before the change shows: then the top does. Only
 * "always" holds what is at the top, too, for what the reader has asked for.
 */
export function useStill() {
  const before = useRef<Position>(null);
  const scroller = useScroller();
  useLayoutEffect(() => {
    const position = before.current;
    if (position === null) return;
    before.current = null;
    if (position.scrolled > 0 && isAtTop(scroller.current)) return;
    restorePosition(position, scroller.current);
  });
  return useCallback(
    (when?: "always") => {
      if (when !== "always" && isFollowing(scroller.current)) return;
      before.current = currentPosition(scroller.current);
    },
    [scroller],
  );
}
