import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { accountApi } from "./accounts";
import { ApiError } from "./api";
import { isKept, type Left, type PageCache } from "./cache";
import { tell } from "./happened";
import type { Kept } from "./kept";
import { type Navigation, pathOf } from "./Link";
import { type Loaded, loadedNow } from "./loaded";
import { noteAnswer } from "./notes/memory";
import type { Account, Connection, Page, View } from "./pagedata.gen";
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
  const at = performance.now();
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
  noteAnswer(view, at);
  if (view.user !== null) tell({ what: "proved", at });
  return view;
}

/**
 * Asks mikao, but not Misskey, whether the reader may still see the pages
 * of an account. The session may have ended in another tab, or belong to
 * another user, whose connections have other ids.
 */
export async function isUsable(account: Account, signal: AbortSignal) {
  const at = performance.now();
  const response = await fetch(`/api/v1${accountApi(account)}`, { signal });
  if (response.status === 401) throw new NeedsDocument(null);
  // That is no answer.
  if (response.status >= 500) throw new Error("mikao failed");
  if (!response.ok) return false;
  const { id, state }: Connection = await response.json();
  tell({ what: "proved", at });
  return id === account.id && state === "active";
}

/** The pause before mikao is asked again if it did not answer. */
const confirmPause = 10_000;

/** Is isUsable, and goes on until there is an answer. */
export async function confirmUsable(account: Account, signal: AbortSignal) {
  for (;;) {
    try {
      return await isUsable(account, signal);
    } catch (error) {
      if (signal.aborted || error instanceof NeedsDocument) throw error;
      await new Promise((done) => setTimeout(done, confirmPause));
      signal.throwIfAborted();
    }
  }
}

/**
 * What a server says of an account or of what a page shows. Everything else
 * that goes wrong may be over soon.
 */
const lasting = new Set([
  "account_deleted",
  "account_suspended",
  "approval_needed",
  "blocked",
  "blocking",
  "list_hidden",
  "no_timeline",
  "not_found_on_server",
  "not_supported",
  "not_to_pass_on",
  "note_hidden",
  "permission_missing",
  "timeline_off",
  "user_unresolved",
]);

/** Says why a page could not be loaded for now, or nothing. */
export function failureOf({ page }: View): string {
  if (page.name === "server-error") {
    return "Something went wrong. Please try again in a moment.";
  }
  return page.name === "server-problem" && !lasting.has(page.data.code)
    ? page.data.message
    : "";
}

export type Answer =
  | { is: "page"; view: View; moment: number; askedAt: number }
  /** The page that is there stays. */
  | { is: "failed"; problem: string }
  | { is: "elsewhere"; to: string | null };

/** How often a page is asked for again if it changed on the way. */
const maxTries = 3;

/**
 * Asks how a page of an account is now, for one that shows. The answer can be
 * another page, which says what is wrong.
 */
export async function askAgain(
  cache: PageCache,
  { href, page, account }: { href: string; page: Page; account: Account },
  signal: AbortSignal,
): Promise<Answer> {
  for (let tries = 1; ; tries++) {
    const { moment } = cache;
    const askedAt = performance.now();
    try {
      const view = await fetchView(href, signal);
      const problem = failureOf(view);
      if (problem !== "") return { is: "failed", problem };
      // Otherwise the reader has changed something meanwhile, which it may lack.
      if (tries === maxTries || cache.isRight(account, page, moment)) {
        return { is: "page", view, moment, askedAt };
      }
    } catch (error) {
      if (signal.aborted) throw error;
      if (error instanceof NeedsDocument) {
        return { is: "elsewhere", to: error.to };
      }
      return { is: "failed", problem: "mikao cannot be reached." };
    }
  }
}

const topOfPage: Position = { anchor: undefined, top: 0, scrolled: 0 };

/** Where to begin on a page that was left at a place. */
export const placeOf = (position: Position | undefined): Position =>
  // What is above the first note may be higher or lower by now.
  position === undefined || position.scrolled <= 0 ? topOfPage : position;

/** For how many entries of the history the place is remembered. */
const maxPlaces = 50;

interface Shown {
  view: View;
  /** The moment at which the page was asked for; PageCache.moment. */
  moment: number;
  loaded: Loaded;
  /**
   * Changes with every page that is visited, and stays if it is reloaded.
   * What was typed or shown on one page must not appear on the next,
   * which may have the same component: that of another user, say.
   */
  visit: number;
  /** Changes whenever the reader gets something else than was there. */
  turn: number;
  kept: Kept;
  /** Where to scroll to, or null to stay. */
  position: Position | null;
  /** Whether the page must not be seen any more. */
  isHidden: boolean;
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
 *
 * Pages of accounts stay in the cache. One of them shows at once, and is asked
 * for again while it does.
 */
export function useNavigation(
  initial: View,
  leave: Navigation["leave"],
  cache: PageCache,
) {
  const [shown, setShown] = useState<Shown>(() => ({
    view: initial,
    moment: 0,
    loaded: loadedNow,
    visit: 0,
    turn: 0,
    kept: new Map(),
    position: null,
    isHidden: false,
  }));
  const now = useRef(shown);
  function change(next: Partial<Shown>) {
    now.current = { ...now.current, ...next };
    setShown(now.current);
  }
  const [loading, setLoading] = useState(false);
  /** Loads what the reader waits for. */
  const running = useRef<AbortController>(null);
  /** Asks how the page is that shows already. */
  const asking = useRef<AbortController>(null);
  // Which entry of the history is shown. After going back, the URL is that
  // of another one until its page has been loaded.
  const entry = useRef<Entry>({ name: "", path: "" });
  const places = useRef(new Map<string, Position>());

  function remember() {
    const { view, kept, moment, isHidden } = now.current;
    const { name, path } = entry.current;
    const position = currentPosition();
    places.current.delete(name);
    places.current.set(name, position);
    for (const old of places.current.keys()) {
      if (places.current.size <= maxPlaces) break;
      places.current.delete(old);
    }
    if (view.account === null || isHidden) return;
    cache.put(view.account, path, {
      page: view.page,
      kept,
      position,
      moment,
      at: Date.now(),
    });
  }

  /** The account whose pages are under a path, if they can be shown. */
  function accountAt(path: string): Account | undefined {
    const address = /^\/a\/([^/]+)\//.exec(path)?.[1];
    return now.current.view.accounts.find(
      (account) => account.address === address && account.state === "active",
    );
  }

  /** Shows another page, or the same one anew. */
  function enter(
    href: string,
    how: "follow" | "back" | "reload",
    { view, moment, askedAt }: Omit<Extract<Answer, { is: "page" }>, "is">,
    left?: Left,
  ) {
    if (how === "follow") {
      remember();
      history.scrollRestoration = "manual";
      history.pushState({ entry: newEntry() }, "", href);
    }
    // After going back, a reload may overtake the request for the page.
    const name = nameEntry(entry.current);
    const another = name !== entry.current.name;
    entry.current = { name, path: pathOf(location) };
    // Until now, the page before may have learnt how it is.
    asking.current?.abort();
    const { visit, turn, kept } = now.current;
    change({
      view,
      moment,
      turn: turn + 1,
      isHidden: false,
      loaded: left
        ? {
            ...loadedNow,
            isOld: true,
            isAsking: true,
            pause: Date.now() - left.at,
          }
        : { ...loadedNow, askedAt },
      ...(another
        ? {
            visit: visit + 1,
            kept: left?.kept ?? new Map(),
            position: placeOf(left?.position ?? places.current.get(name)),
          }
        : { kept, position: null }),
    });
    setLoading(false);
  }

  /** Forgets everything if a view is for another reader. */
  function notice({ user, page }: View) {
    // mikao may have failed to find out who it is.
    if (page.name === "server-error") return;
    if (user?.name === now.current.view.user?.name) return;
    places.current.clear();
    tell({ what: "forgotten" });
  }

  async function show(
    href: string,
    how: "follow" | "back" | "reload",
    { anew = false } = {},
  ) {
    running.current?.abort();
    const request = new AbortController();
    const { signal } = request;
    running.current = request;
    const path = pathOf(new URL(href, location.href));
    const account = how === "reload" || anew ? undefined : accountAt(path);
    try {
      let left = account && cache.take(account, path);
      const arrival = account && !left && cache.arrival(account, path);
      if (arrival) {
        // Asking a second time would take longer.
        setLoading(true);
        await arrival;
        if (signal.aborted) return;
        left = cache.take(account, path);
      }
      if (account && left) {
        const asksFirst = !cache.isProved();
        if (asksFirst) setLoading(true);
        if (!asksFirst || (await isUsable(account, signal))) {
          if (signal.aborted) return;
          // All else is as it was heard last, not as it was then.
          const view = { ...now.current.view, account, page: left.page };
          enter(href, how, { view, moment: left.moment, askedAt: 0 }, left);
          goOn(account, left, asksFirst);
          return;
        }
        cache.forget(account);
      }
      setLoading(true);
      const { moment } = cache;
      const askedAt = performance.now();
      const view = await fetchView(href, signal);
      if (signal.aborted) return;
      notice(view);
      enter(href, how, { view, moment, askedAt });
    } catch {
      if (!signal.aborted) leave(href);
    }
  }

  /** Takes the page away at once, while the document or another one loads. */
  function hide() {
    asking.current?.abort();
    change({ isHidden: true, kept: new Map() });
  }
  function expire() {
    hide();
    places.current.clear();
    tell({ what: "forgotten" });
    leave(location.href);
  }

  /** Asks how a page is that shows as it was left. */
  function goOn(account: Account, left: Left, isConfirmed: boolean) {
    const request = new AbortController();
    const { signal } = request;
    asking.current = request;
    const { page } = left;
    const { href } = location;
    const { path } = entry.current;

    async function confirm() {
      if (isConfirmed || (await confirmUsable(account, signal))) return;
      if (signal.aborted) return;
      cache.forget(account);
      hide();
      void show(location.href, "reload");
    }
    async function renew() {
      const answer = await askAgain(cache, { href, page, account }, signal);
      if (signal.aborted) return;
      const { loaded, visit, turn } = now.current;
      if (answer.is === "failed") {
        const { problem } = answer;
        change({ loaded: { ...loaded, isAsking: false, problem } });
      } else if (answer.is === "elsewhere") {
        if (answer.to === null) expire();
        else leave(location.href);
      } else {
        const { view, moment, askedAt } = answer;
        const { pause } = loaded;
        const isSame =
          view.page.name === page.name && view.account?.id === account.id;
        notice(view);
        if (!isSame) cache.remove(account, path);
        change({
          view,
          moment,
          ...(isSame
            ? { loaded: { ...loadedNow, goesOn: true, askedAt, pause } }
            : {
                loaded: { ...loadedNow, askedAt },
                visit: visit + 1,
                turn: turn + 1,
                kept: new Map(),
                position: topOfPage,
              }),
        });
      }
    }
    confirm().catch(() => {
      if (!signal.aborted) expire();
    });
    void renew().catch(() => {});
  }

  /** Gets the page of an account anew because the reader wants that. */
  async function refresh() {
    const { account, page } = now.current.view;
    if (account === null) {
      void show(location.href, "reload");
      return;
    }
    running.current?.abort();
    const request = new AbortController();
    const { signal } = request;
    running.current = request;
    let answer: Answer;
    try {
      answer = await askAgain(
        cache,
        { href: location.href, page, account },
        signal,
      );
    } catch (error) {
      if (signal.aborted) return; // For another page.
      throw error;
    }
    if (signal.aborted) return;
    if (answer.is === "failed") throw new ApiError("failed", answer.problem);
    if (answer.is === "elsewhere") {
      if (answer.to === null) expire();
      else leave(location.href);
      return;
    }
    notice(answer.view);
    enter(location.href, "reload", answer);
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
      asking.current?.abort();
    };
  }, []);

  const { visit, position } = shown;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once a visit
  useLayoutEffect(() => {
    if (position !== null) restorePosition(position);
  }, [visit]);

  /** Whether a link leads to the page that shows, and not to one that loads. */
  const isHere = (href: string) =>
    pathOf(location) === entry.current.path &&
    pathOf(new URL(href, location.href)) === entry.current.path &&
    isKept(now.current.view.page) &&
    !now.current.isHidden;

  return {
    view: shown.view,
    kept: shown.kept,
    loaded: shown.loaded,
    isHidden: shown.isHidden,
    visit,
    turn: shown.turn,
    loading,
    navigate(href: string, options?: { anew?: boolean }) {
      if (isHere(href) && !options?.anew) {
        running.current?.abort();
        setLoading(false);
        scrollTo(0, 0);
      } else if (mayLeave()) void show(href, "follow", options);
    },
    reload: () => void show(location.href, "reload"),
    refresh,
  };
}
