import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { accountApi } from "./accounts";
import type { Kept } from "./kept";
import { type Navigation, pathOf } from "./Link";
import type { Account, Connection, View } from "./pagedata.gen";
import { isKnown } from "./pages";
import { currentPosition, type Position, restorePosition } from "./position";
import { mayLeave } from "./unsent";

// Go alone decides which page a URL shows. The browser asks it for the
// view of the next URL instead of keeping a second table of routes.

/** Only a document can show the page, which is perhaps another one. */
export class NeedsDocument extends Error {
  constructor(
    /** Where the page is, or null if nobody is logged in. */
    readonly to: string | null,
  ) {
    super("page needs a document");
  }
}

export async function fetchView(
  href: string,
  signal: AbortSignal,
): Promise<View> {
  const url = new URL(href, location.href);
  const response = await fetch(`/api/v1/pages${url.pathname}${url.search}`, {
    signal,
  });
  // The document redirects to the login, or wherever the page is.
  if (response.status === 401) throw new NeedsDocument(null);
  if (response.status === 409) {
    throw new NeedsDocument((await response.json()).error.to);
  }
  // Pages such as "not found" come with an error status.
  const view: View = await response.json();
  if (!isKnown(view.page)) {
    throw new Error("page is newer than this script");
  }
  return view;
}

/**
 * Asks mikao, but not Misskey, whether the reader may still see the pages
 * of an account. The session may have ended in another tab, or belong to
 * another user, whose connections have other ids.
 */
export async function isUsable(account: Account, signal: AbortSignal) {
  const response = await fetch(`/api/v1${accountApi(account)}`, { signal });
  if (response.status === 401) throw new NeedsDocument(null);
  if (!response.ok) return false;
  const { id, state }: Connection = await response.json();
  return id === account.id && state === "active";
}

/** What is remembered of a page that the reader has left. */
interface Left {
  position: Position;
  /** Only of pages of an account that keep something. */
  page: { view: View; account: Account; kept: Kept } | null;
}

const topOfPage: Position = { anchor: undefined, top: 0, scrolled: 0 };

/** How many pages are remembered. */
const maxLeft = 10;

interface Shown {
  view: View;
  /**
   * Changes with every page that is visited, and stays if it is reloaded.
   * What was typed or shown on one page must not appear on the next,
   * which may have the same component: that of another user, say.
   */
  visit: number;
  kept: Kept;
  /** Where to scroll to, or null to stay. */
  position: Position | null;
}

let entries = 0;
/** Names an entry of the history; other documents have made some too. */
const newEntry = () => `${Date.now()}-${++entries}`;

interface Entry {
  name: string;
  path: string;
}

/** Names the entry that the URL belongs to, unless it has a name. */
function nameEntry(shown: Entry): string {
  const name: unknown = history.state?.entry;
  if (typeof name === "string") return name;
  // Moving to a fragment makes an entry too, but of the same page.
  const same = pathOf(location) === shown.path;
  const given = same ? shown.name : newEntry();
  history.replaceState({ ...history.state, entry: given }, "");
  return given;
}

/**
 * Holds the current view and changes it on navigation. Where that fails,
 * the browser loads the document itself, through leave.
 */
export function useNavigation(initial: View, leave: Navigation["leave"]) {
  const [shown, setShown] = useState<Shown>(() => ({
    view: initial,
    visit: 0,
    kept: new Map(),
    position: null,
  }));
  const [loading, setLoading] = useState(false);
  const running = useRef<AbortController>(null);
  // Which entry of the history is shown. After going back, the URL is that
  // of another one until its page has been loaded.
  const entry = useRef<Entry>({ name: "", path: "" });
  const left = useRef(new Map<string, Left>());

  function remember() {
    const { view, kept } = shown;
    const { account } = view;
    left.current.delete(entry.current.name);
    left.current.set(entry.current.name, {
      position: currentPosition(),
      page: account && kept.size > 0 ? { view, account, kept } : null,
    });
    for (const name of left.current.keys()) {
      if (left.current.size <= maxLeft) break;
      left.current.delete(name);
    }
  }

  async function show(href: string, how: "follow" | "back" | "reload") {
    running.current?.abort();
    const request = new AbortController();
    running.current = request;
    setLoading(true);
    try {
      const found =
        how === "back" ? left.current.get(nameEntry(entry.current)) : undefined;
      const page =
        found?.page && (await isUsable(found.page.account, request.signal))
          ? found.page
          : undefined;
      const view = page?.view ?? (await fetchView(href, request.signal));
      if (request.signal.aborted) return;
      if (view.user?.name !== shown.view.user?.name) left.current.clear();
      else if (how === "follow") remember();
      if (how === "follow") {
        history.scrollRestoration = "manual";
        history.pushState({ entry: newEntry() }, "", href);
      }
      // After going back, a reload may overtake the request for the page.
      const name = nameEntry(entry.current);
      const another = name !== entry.current.name;
      entry.current = { name, path: pathOf(location) };
      setShown((last) =>
        another
          ? {
              view,
              visit: last.visit + 1,
              kept: page?.kept ?? new Map(),
              position: found?.position ?? topOfPage,
            }
          : { ...last, view, position: null },
      );
      setLoading(false);
    } catch {
      if (!request.signal.aborted) leave(href);
    }
  }

  const back = useRef(() => {});
  useEffect(() => {
    back.current = () => {
      // Moving between fragments of a page fires popstate too.
      if (nameEntry(entry.current) === entry.current.name) {
        running.current?.abort();
        setLoading(false);
        return;
      }
      // The browser would scroll before the page is there.
      history.scrollRestoration = "manual";
      remember();
      void show(location.href, "back");
    };
  });
  useEffect(() => {
    entry.current = {
      name: nameEntry(entry.current),
      path: pathOf(location),
    };
    const controller = new AbortController();
    const { signal } = controller;
    addEventListener("popstate", () => back.current(), { signal });
    // The browser can do it when it loads the document again.
    addEventListener(
      "pagehide",
      () => {
        history.scrollRestoration = "auto";
      },
      { signal },
    );
    // It may also bring back this document from before a logout.
    addEventListener(
      "pageshow",
      (event) => {
        if (event.persisted) location.reload();
      },
      { signal },
    );
    return () => {
      controller.abort();
      running.current?.abort();
    };
  }, []);

  const { visit, position } = shown;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once a visit
  useLayoutEffect(() => {
    if (position !== null) restorePosition(position);
  }, [visit]);

  return {
    view: shown.view,
    kept: shown.kept,
    visit,
    loading,
    navigate: (href: string) => {
      if (mayLeave()) void show(href, "follow");
    },
    reload: () => void show(location.href, "reload"),
  };
}
