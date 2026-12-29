import type { Scroller } from "../position";

/** How long something must be on the screen to count as seen. */
export const seenAfter = 1_000;

/** What only the reader does. Scrolling can also be the work of a script. */
const acts = ["pointerdown", "keydown", "wheel", "touchmove"];

/**
 * Calls seen once an element has been on the screen for a while without a
 * break, in a tab that shows. A tab in the background, or a page that the
 * browser loads in advance, waits until the reader comes. Returns a
 * function that ends it.
 *
 * A column is on the screen while the reader looks at others. So something in
 * one that scrolls by itself also needs that they do something there.
 */
export function whenSeen(
  element: Element,
  seen: () => void,
  scroller: Scroller = null,
): () => void {
  let onScreen = false;
  let isRead = scroller === null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function look() {
    clearTimeout(timer);
    if (onScreen && isRead && document.visibilityState === "visible") {
      timer = setTimeout(() => {
        end();
        seen();
      }, seenAfter);
    }
  }
  function act() {
    if (isRead) return;
    isRead = true;
    look();
  }
  const observer = new IntersectionObserver((entries) => {
    onScreen = entries.at(-1)?.isIntersecting ?? false;
    look();
  });
  function end() {
    clearTimeout(timer);
    observer.disconnect();
    document.removeEventListener("visibilitychange", look);
    for (const name of acts) scroller?.removeEventListener(name, act);
  }
  observer.observe(element);
  document.addEventListener("visibilitychange", look);
  for (const name of acts) {
    scroller?.addEventListener(name, act, { passive: true });
  }
  return end;
}
