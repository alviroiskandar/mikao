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
  /** The next ones, for when the first is gone by then. */
  others?: { anchor: string | undefined; top: number }[];
  /** How far the page is scrolled, for pages without such elements. */
  scrolled: number;
}

const anchors = (scroller: Scroller) =>
  Array.from(
    (scroller ?? document).querySelectorAll<HTMLElement>("[data-anchor]"),
  );

/** How many elements after the first one are remembered. */
const maxOthers = 5;

export function currentPosition(scroller: Scroller = null): Position {
  const { top } = edges(scroller);
  const all = anchors(scroller);
  const index = all.findIndex(
    (element) => element.getBoundingClientRect().bottom > top,
  );
  const [first, ...others] = (
    index < 0 ? [] : all.slice(index, index + 1 + maxOthers)
  ).map((element) => ({
    anchor: element.dataset.anchor,
    top: element.getBoundingClientRect().top - top,
  }));
  return {
    anchor: first?.anchor,
    top: first?.top ?? 0,
    ...(others.length > 0 && { others }),
    scrolled: scrolledBy(scroller),
  };
}

const scrolledBy = (scroller: Scroller) => scroller?.scrollTop ?? scrollY;

/** Whether nothing is above what the reader looks at. */
export const isAtTop = (scroller: Scroller) => scrolledBy(scroller) <= 0;

/**
 * Whether the reader is at the top to see what comes, so that new things there
 * may move the rest down. Not with a dialog open, which is about something in
 * the page, nor while a video plays.
 */
export const isFollowing = (scroller: Scroller) =>
  isAtTop(scroller) &&
  document.querySelector("dialog[open]") === null &&
  !Array.from((scroller ?? document).querySelectorAll("video")).some(
    ({ paused }) => !paused,
  );

/** Scrolls so that the reader looks at the same as before. */
export function restorePosition(
  { anchor, top, others = [], scrolled }: Position,
  scroller: Scroller = null,
) {
  const all = anchors(scroller);
  for (const place of [{ anchor, top }, ...others]) {
    const same = all.find(({ dataset }) => dataset.anchor === place.anchor);
    if (place.anchor === undefined || same === undefined) continue;
    const now = same.getBoundingClientRect().top - edges(scroller).top;
    (scroller ?? window).scrollBy(0, now - place.top);
    return;
  }
  (scroller ?? window).scrollTo(0, scrolled);
}

const place = (id: string, scroller: Scroller) =>
  (scroller ?? document).querySelector(`[data-anchor="${CSS.escape(id)}"]`);

/** Whether the reader is doing something at a place in a list. */
export function isInUse(id: string, scroller: Scroller): boolean {
  const element = place(id, scroller);
  return (
    element !== null &&
    (element.contains(document.activeElement) ||
      element.querySelector("textarea, dialog[open]") !== null)
  );
}

/** Whether a place in a list is on the screen or above it, or in use. */
export function isNeeded(id: string, scroller: Scroller): boolean {
  const element = place(id, scroller);
  return (
    element !== null &&
    (element.getBoundingClientRect().top < edges(scroller).bottom ||
      element.contains(document.activeElement))
  );
}
