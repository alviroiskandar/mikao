/** How long something must be on the screen to count as seen. */
export const seenAfter = 1_000;

/**
 * Calls seen once an element has been on the screen for a while without a
 * break, in a tab that shows. A tab in the background, or a page that the
 * browser loads in advance, waits until the reader comes. Returns a
 * function that ends it.
 */
export function whenSeen(element: Element, seen: () => void): () => void {
  let onScreen = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  function look() {
    clearTimeout(timer);
    if (onScreen && document.visibilityState === "visible") {
      timer = setTimeout(() => {
        end();
        seen();
      }, seenAfter);
    }
  }
  const observer = new IntersectionObserver((entries) => {
    onScreen = entries.at(-1)?.isIntersecting ?? false;
    look();
  });
  function end() {
    clearTimeout(timer);
    observer.disconnect();
    document.removeEventListener("visibilitychange", look);
  }
  observer.observe(element);
  document.addEventListener("visibilitychange", look);
  return end;
}
