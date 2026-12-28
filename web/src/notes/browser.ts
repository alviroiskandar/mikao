import { type CSSProperties, useSyncExternalStore } from "react";

const never = () => () => {};

/**
 * Returns style once React runs the page in a browser. The content
 * security policy blocks style attributes in documents but not what
 * scripts set, so the renderer must leave them out. Prefer a class; this
 * is for values that no class can name in advance.
 */
export function useBrowserStyle(
  style: CSSProperties | undefined,
): CSSProperties | undefined {
  const inBrowser = useSyncExternalStore(
    never,
    () => true,
    () => false,
  );
  return inBrowser ? style : undefined;
}

const step = 30_000;
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | undefined;

function subscribe(listener: () => void) {
  listeners.add(listener);
  timer ??= setInterval(() => {
    for (const notify of listeners) notify();
  }, step);
  return () => {
    listeners.delete(listener);
    if (listeners.size > 0) return;
    clearInterval(timer);
    timer = undefined;
  };
}

/**
 * Returns the time, up to 30 seconds late, and keeps it current. It is
 * null until React has taken over the page, so that the first rendering
 * is the same on the server and in the browser.
 */
export function useNow(): number | null {
  return useSyncExternalStore(
    subscribe,
    () => Math.floor(Date.now() / step) * step,
    () => null,
  );
}
