import { useCallback, useLayoutEffect, useRef } from "react";

import { currentPosition, type Position, restorePosition } from "./position";

/**
 * Returns a function to call right before a change of the page above what
 * the reader looks at. What they look at then stays where it is.
 */
export function useStill() {
  const before = useRef<Position>(null);
  useLayoutEffect(() => {
    if (before.current === null) return;
    restorePosition(before.current);
    before.current = null;
  });
  return useCallback(() => {
    before.current = currentPosition();
  }, []);
}
