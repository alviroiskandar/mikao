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
