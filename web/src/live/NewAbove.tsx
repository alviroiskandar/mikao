import { ArrowUp } from "lucide-react";
import { type RefObject, useEffect } from "react";

import { useKept } from "../kept";
import { count } from "../notes/Poll";
import { useScroller } from "../position";

/**
 * Counts what was added above what the reader looks at. top is an element
 * at the beginning of the list: once it is on the screen, they have seen it.
 * Until then it counts, also if they go to another page and come back.
 */
export function useAbove(top: RefObject<Element | null>) {
  const [above, setAbove] = useKept("above", 0);
  useEffect(() => {
    if (above === 0 || top.current === null) return;
    const observer = new IntersectionObserver((entries) => {
      if (entries.at(-1)?.isIntersecting) setAbove(0);
    });
    observer.observe(top.current);
    return () => observer.disconnect();
  }, [above, top, setAbove]);
  return {
    above,
    addAbove: (added: number) => setAbove((last) => last + added),
    /** Another list has taken the place of the one that they were added to. */
    clearAbove: () => setAbove(0),
  };
}

/** Leads to what was added above, without moving anything by itself. */
export function NewAbove({ above, what }: { above: number; what: string }) {
  const scroller = useScroller();
  if (above === 0) return null;
  return (
    <button
      type="button"
      className="main-button new-above"
      onClick={() => (scroller.current ?? window).scrollTo(0, 0)}
    >
      <ArrowUp />
      {count(above, what)} above
    </button>
  );
}
