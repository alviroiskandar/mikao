import { useCallback, useEffect, useRef, useState } from "react";

import type { Kept } from "../kept";
import { fetchView, isUsable, NeedsDocument } from "../navigation";
import type { Account, View } from "../pagedata.gen";
import {
  currentPosition,
  type Position,
  restorePosition,
  type Scroller,
} from "../position";
import { inTurn } from "./turns";

/** A page of an account as a column shows it, or has shown it. */
interface Page {
  path: string;
  view: View;
  kept: Kept;
  loadedAt: number;
}

interface Shown extends Page {
  /** Changes with every page, and stays if it is only loaded again. */
  visit: number;
  /** Where to scroll to, or null to stay. */
  position: Position | null;
}

interface Options {
  account: Account;
  /** Who is logged in, as far as the document knows. */
  user: string;
  /** The page to show and those one came through, the first one first. */
  paths: string[];
  /** Whether to load it at all. */
  on: boolean;
  scroller: { readonly current: Scroller };
  /** Is told that the page has another address. */
  moved: (path: string) => void;
  /** Loads the whole document again: somebody else is logged in, or nobody. */
  expired: () => void;
}

const topOfPage: Position = { anchor: undefined, top: 0, scrolled: 0 };

/** Names a place in the history of a column. */
const nameOf = (paths: string[]) => `${paths.length} ${paths.at(-1)}`;

/**
 * Notifications are asked for again: the numbers and marks of old ones are
 * wrong by then.
 */
const staysFresh = ({ view }: Page) => view.page.name !== "notifications";

/**
 * Loads the page that a column shows, and keeps those that one can go back to.
 * It does for a column what useNavigation does for a document.
 */
export function useColumnPage(options: Options) {
  const { account, paths, on, scroller } = options;
  const [shown, setShown] = useState<Shown | null>(null);
  const [problem, setProblem] = useState("");
  const [loading, setLoading] = useState(false);
  const [again, setAgain] = useState(0);
  const latest = useRef(options);
  const now = useRef<{ name: string; shown: Shown } | null>(null);
  const left = useRef(new Map<string, Page & { position: Position }>());
  useEffect(() => {
    latest.current = options;
  });

  const path = paths.at(-1) as string;
  const name = nameOf(paths);

  // biome-ignore lint/correctness/useExhaustiveDependencies: again asks anew
  useEffect(() => {
    if (!on) return;
    const { paths, user } = latest.current;
    // What lies ahead is not kept.
    const names = paths.map((_, i) => nameOf(paths.slice(0, i + 1)));
    const last = now.current;
    if (last && last.name !== name && names.includes(last.name)) {
      const { visit: _, ...page } = last.shown;
      left.current.set(last.name, {
        ...page,
        position: currentPosition(scroller.current),
      });
    }
    const found = last?.name === name ? undefined : left.current.get(name);
    for (const old of left.current.keys()) {
      if (!names.includes(old) || old === name) left.current.delete(old);
    }

    const request = new AbortController();
    const { signal } = request;
    async function load() {
      setLoading(true);
      setProblem("");
      let page: Page | undefined;
      if (found && staysFresh(found) && (await isUsable(account, signal))) {
        page = found;
        // The list goes on from there by itself.
        page.kept.delete("shown before");
      }
      if (page === undefined) {
        const view = await inTurn(account.id, signal, () =>
          fetchView(path, signal),
        );
        // It names nobody, as mikao may not have found out who it is.
        if (view.page.name === "server-error") throw new Error("mikao failed");
        if (view.user?.name !== user || view.account?.id !== account.id) {
          latest.current.expired();
          return;
        }
        page = { path, view, kept: new Map(), loadedAt: Date.now() };
      }
      if (signal.aborted) return;
      const isSame = now.current?.name === name;
      const next: Shown = {
        ...page,
        kept: isSame && now.current ? now.current.shown.kept : page.kept,
        visit: (now.current?.shown.visit ?? 0) + (isSame ? 0 : 1),
        position: isSame ? null : (found?.position ?? topOfPage),
      };
      now.current = { name, shown: next };
      setShown(next);
      setLoading(false);
    }
    load().catch((error: unknown) => {
      if (signal.aborted) return;
      setLoading(false);
      if (error instanceof NeedsDocument) {
        if (error.to === null) latest.current.expired();
        else latest.current.moved(error.to);
        return;
      }
      setProblem("This could not be loaded.");
    });
    return () => request.abort();
  }, [on, name, path, account.id, again]);

  const reload = useCallback(() => setAgain((last) => last + 1), []);

  /** To be called once the page is there. */
  const settle = useCallback(() => {
    const position = now.current?.shown.position;
    if (position) restorePosition(position, scroller.current);
  }, [scroller]);

  return { shown, problem, loading, reload, settle };
}
