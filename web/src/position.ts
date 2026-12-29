import { createContext, type RefObject, useContext } from "react";

/**
 * The element that scrolls what a component belongs to. It is the document,
 * for which this has null, or a column of advanced mode.
 */
export const ScrollerContext = createContext<RefObject<HTMLElement | null>>({
  current: null,
});
export const useScroller = () => useContext(ScrollerContext);

/** What scrolls, or null for the document. */
export type Scroller = HTMLElement | null;

/** Where the part of it that is on the screen begins and ends. */
function edges(scroller: Scroller): { top: number; bottom: number } {
  return scroller?.getBoundingClientRect() ?? { top: 0, bottom: innerHeight };
}

/**
 * What the reader looks at: the first element on the screen that has the
 * attribute data-anchor, and how far from the top it is. The height of
 * what comes before it may change, for example when a long text is
 * collapsed again.
 */
export interface Position {
  anchor: string | undefined;
  top: number;
  /** How far the page is scrolled, for pages without such elements. */
  scrolled: number;
}

const anchors = (scroller: Scroller) =>
  Array.from(
    (scroller ?? document).querySelectorAll<HTMLElement>("[data-anchor]"),
  );

export function currentPosition(scroller: Scroller = null): Position {
  const { top } = edges(scroller);
  const first = anchors(scroller).find(
    (element) => element.getBoundingClientRect().bottom > top,
  );
  return {
    anchor: first?.dataset.anchor,
    top: (first?.getBoundingClientRect().top ?? top) - top,
    scrolled: scroller?.scrollTop ?? scrollY,
  };
}

/** Scrolls so that the reader looks at the same as before. */
export function restorePosition(
  { anchor, top, scrolled }: Position,
  scroller: Scroller = null,
) {
  const same = anchors(scroller).find(
    (element) => element.dataset.anchor === anchor,
  );
  if (anchor !== undefined && same) {
    const now = same.getBoundingClientRect().top - edges(scroller).top;
    (scroller ?? window).scrollBy(0, now - top);
  } else {
    (scroller ?? window).scrollTo(0, scrolled);
  }
}

/** Whether a place in a list is on the screen or above it, or in use. */
export function isNeeded(id: string, scroller: Scroller): boolean {
  const element = (scroller ?? document).querySelector(
    `[data-anchor="${CSS.escape(id)}"]`,
  );
  return (
    element !== null &&
    (element.getBoundingClientRect().top < edges(scroller).bottom ||
      element.contains(document.activeElement))
  );
}
