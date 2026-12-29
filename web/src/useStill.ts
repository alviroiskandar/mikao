import { useCallback, useLayoutEffect, useRef } from "react";

import {
  currentPosition,
  type Position,
  restorePosition,
  useScroller,
} from "./position";

/**
 * Returns a function to call right before a change of the page above what
 * the reader looks at. What they look at then stays where it is.
 */
export function useStill() {
  const before = useRef<Position>(null);
  const scroller = useScroller();
  useLayoutEffect(() => {
    if (before.current === null) return;
    restorePosition(before.current, scroller.current);
    before.current = null;
  });
  return useCallback(() => {
    before.current = currentPosition(scroller.current);
  }, [scroller]);
}
