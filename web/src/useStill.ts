import { useCallback, useLayoutEffect, useRef } from "react";

import {
  currentPosition,
  isAtTop,
  type Position,
  restorePosition,
  useScroller,
} from "./position";

/**
 * Returns a function to call right before a change of the page above what
 * the reader looks at. What they look at then stays where it is, unless they
 * go to the top before the change shows.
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
  return useCallback(() => {
    before.current = currentPosition(scroller.current);
  }, [scroller]);
}
