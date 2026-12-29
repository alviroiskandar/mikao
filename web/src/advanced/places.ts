import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { accountPath } from "../accounts";
import type { Account, Column } from "../pagedata.gen";
import { pathOfColumn } from "./layout";

// Where one has gone in each column, beyond the page that it is for. That is
// in the state of the history, so the button of the browser goes back in
// whichever column one has gone on last, and loading the document again keeps
// it. The address stays /columns.

/** By the ids of the columns, the pages that one went to, the last one last. */
type Trails = Readonly<Record<string, string[]>>;

/** What a column remembers at most. */
const maxTrail = 20;

function readTrails(): Trails {
  const found: unknown = history.state?.columns;
  return typeof found === "object" && found !== null ? (found as Trails) : {};
}

const writeTrails = (trails: Trails, how: "pushState" | "replaceState") =>
  // The page is the same for useNavigation, as its entry keeps its name.
  history[how]({ ...history.state, columns: trails }, "");

export function useTrails() {
  const [trails, setTrails] = useState<Trails>({});
  const latest = useRef(trails);

  // Not at first: the document shows the columns as they begin.
  useLayoutEffect(() => {
    const read = () => {
      latest.current = readTrails();
      setTrails(latest.current);
    };
    read();
    addEventListener("popstate", read);
    return () => removeEventListener("popstate", read);
  }, []);

  function set(id: string, trail: string[], how: "pushState" | "replaceState") {
    latest.current = { ...latest.current, [id]: trail.slice(-maxTrail) };
    writeTrails(latest.current, how);
    setTrails(latest.current);
  }
  const of = (id: string) => latest.current[id] ?? [];

  return {
    /** The pages of a column. What is of another account does not count. */
    pathsOf(column: Column, account: Account): string[] {
      const base = accountPath(account);
      const trail = trails[column.id];
      const further = Array.isArray(trail) ? trail : [];
      return [
        base + pathOfColumn(column),
        ...further.filter((path) => String(path).startsWith(`${base}/`)),
      ];
    },
    go: (id: string, path: string) => set(id, [...of(id), path], "pushState"),
    back: (id: string) => set(id, of(id).slice(0, -1), "pushState"),
    /** Says that the page which shows has another address. */
    moved: (id: string, path: string) =>
      set(id, [...of(id).slice(0, -1), path], "replaceState"),
  };
}

/** Which columns are on the screen now, and which have ever been. */
export function useOnScreen() {
  const [state, setState] = useState<{
    now: ReadonlySet<string>;
    ever: ReadonlySet<string>;
  }>({ now: new Set(), ever: new Set() });
  const [observer, setObserver] = useState<IntersectionObserver | null>(null);

  useEffect(() => {
    const look = (entries: IntersectionObserverEntry[]) =>
      setState((last) => {
        const now = new Set(last.now);
        for (const { target, isIntersecting } of entries) {
          const id = (target as HTMLElement).dataset.column ?? "";
          if (isIntersecting) now.add(id);
          else now.delete(id);
        }
        return { now, ever: new Set([...last.ever, ...now]) };
      });
    // One that only touches the edge is not on the screen.
    const made = new IntersectionObserver(look, { rootMargin: "0px -8px" });
    setObserver(made);
    return () => made.disconnect();
  }, []);
  return { ...state, observer };
}
