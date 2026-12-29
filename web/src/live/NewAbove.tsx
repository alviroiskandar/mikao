import { ArrowUp } from "lucide-react";
import { type RefObject, useEffect, useState } from "react";

import { count } from "../notes/Poll";

/**
 * Counts what was added above what the reader looks at. top is an element
 * at the beginning of the list: once it is on the screen, they have seen it.
 */
export function useAbove(top: RefObject<Element | null>) {
  const [above, setAbove] = useState(0);
  useEffect(() => {
    if (above === 0 || top.current === null) return;
    const observer = new IntersectionObserver((entries) => {
      if (entries.at(-1)?.isIntersecting) setAbove(0);
    });
    observer.observe(top.current);
    return () => observer.disconnect();
  }, [above, top]);
  return {
    above,
    addAbove: (added: number) => setAbove((last) => last + added),
  };
}

/** Leads to what was added above, without moving anything by itself. */
export function NewAbove({ above, what }: { above: number; what: string }) {
  if (above === 0) return null;
  return (
    <button
      type="button"
      className="main-button new-above"
      onClick={() => scrollTo(0, 0)}
    >
      <ArrowUp />
      {count(above, what)} above
    </button>
  );
}

/** Whether a place in a list is on the screen or above it, or in use. */
export function isNeeded(id: string): boolean {
  const element = document.querySelector(`[data-anchor="${CSS.escape(id)}"]`);
  return (
    element !== null &&
    (element.getBoundingClientRect().top < innerHeight ||
      element.contains(document.activeElement))
  );
}
