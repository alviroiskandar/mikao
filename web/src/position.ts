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

const anchors = () =>
  Array.from(document.querySelectorAll<HTMLElement>("[data-anchor]"));

export function currentPosition(): Position {
  const first = anchors().find(
    (element) => element.getBoundingClientRect().bottom > 0,
  );
  return {
    anchor: first?.dataset.anchor,
    top: first?.getBoundingClientRect().top ?? 0,
    scrolled: scrollY,
  };
}

/** Scrolls so that the reader looks at the same as before. */
export function restorePosition({ anchor, top, scrolled }: Position) {
  const same = anchors().find((element) => element.dataset.anchor === anchor);
  if (anchor !== undefined && same) {
    scrollBy(0, same.getBoundingClientRect().top - top);
  } else {
    scrollTo(0, scrolled);
  }
}
