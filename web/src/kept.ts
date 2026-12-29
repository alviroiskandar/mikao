import { createContext, useContext, useEffect, useState } from "react";

/** What a page keeps for when the reader comes back to it, by name. */
export type Kept = Map<string, unknown>;

export const KeptContext = createContext<Kept>(new Map());

/**
 * Like useState, for a page of an account. When the reader comes back to it,
 * the state is as the reader left it; docs/design/06-web.md. It is kept
 * in the memory of the document only, which a logout replaces.
 */
export function useKept<T>(name: string, initial: T) {
  const kept = useContext(KeptContext);
  const [value, setValue] = useState<T>(() =>
    kept.has(name) ? (kept.get(name) as T) : initial,
  );
  useEffect(() => {
    kept.set(name, value);
  }, [kept, name, value]);
  return [value, setValue] as const;
}
