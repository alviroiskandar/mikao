import {
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { useAccounts } from "../accounts";
import { ApiError } from "../api";
import { CacheContext, isKept, type Left } from "../cache";
import { listenToAll, tell } from "../happened";
import type { Kept } from "../kept";
import { ReaderContext } from "../Link";
import { type Loaded, loadedNow } from "../loaded";
import {
  type Answer,
  askAgain,
  confirmUsable,
  fetchView,
  isUsable,
  NeedsDocument,
  placeOf,
} from "../navigation";
import type { Account, View } from "../pagedata.gen";
import {
  currentPosition,
  type Position,
  restorePosition,
  type Scroller,
} from "../position";
import { hasUnsent } from "../unsent";
import { inTurn } from "./turns";

interface Shown {
  view: View;
  path: string;
  /** The moment at which the page was asked for; PageCache.moment. */
  moment: number;
  loaded: Loaded;
  kept: Kept;
  /** Changes with every page, and stays if it is only loaded again. */
  visit: number;
  /** Where to scroll to. */
  position: Position | undefined;
}

interface Options {
  account: Account;
  /** The page to show and those one came through, the first one first. */
  paths: string[];
  /** Whether to load it at all. */
  on: boolean;
  scroller: { readonly current: Scroller };
  /** What unsent text in the column belongs to. */
  part: object;
  /** Is told that the page has another address. */
  moved: (path: string) => void;
  /** Loads the whole document again: somebody else is logged in, or nobody. */
  expired: () => void;
}

/** Names a place in the history of a column. */
const nameOf = (paths: string[]) => `${paths.length} ${paths.at(-1)}`;

/**
 * Loads the page that a column shows. It does for a column what useNavigation
 * does for a document, and shares the kept pages with that: one that was shown
 * before shows at once, and is asked for again while it does.
 */
export function useColumnPage(options: Options) {
  const { account, paths, on, scroller } = options;
  const { all } = useAccounts();
  const user = useContext(ReaderContext);
  const cache = useContext(CacheContext);
  const [shown, setShown] = useState<Shown | null>(null);
  const [problem, setProblem] = useState("");
  const [loading, setLoading] = useState(false);
  /** Whether nobody may see the column any more. */
  const [isGone, setGone] = useState(false);
  const path = paths.at(-1) as string;
  const name = nameOf(paths);

  const now = useRef<{ name: string; shown: Shown } | null>(null);
  /** The places on pages that are not kept, by the names above. */
  const places = useRef(new Map<string, Position>());
  /** Loads what the reader waits for. */
  const running = useRef<AbortController>(null);
  /** Asks how the page is that shows already. */
  const asking = useRef<AbortController>(null);
  /** The page that is to show as if it had never been there. */
  const anew = useRef<string>(null);

  function change(next: Partial<Shown>) {
    if (now.current === null) return;
    now.current.shown = { ...now.current.shown, ...next };
    setShown(now.current.shown);
  }

  function enter(
    { view, moment, askedAt }: Omit<Extract<Answer, { is: "page" }>, "is">,
    left?: Left,
  ) {
    const last = now.current;
    const isSame = last?.name === name;
    asking.current?.abort();
    const next: Shown = {
      view,
      path,
      moment,
      loaded: left
        ? {
            ...loadedNow,
            isOld: true,
            isAsking: true,
            pause: Date.now() - left.at,
          }
        : { ...loadedNow, askedAt },
      visit: (last?.shown.visit ?? 0) + (isSame ? 0 : 1),
      kept: isSame && last ? last.shown.kept : (left?.kept ?? new Map()),
      position: isSame
        ? undefined
        : placeOf(left?.position ?? places.current.get(name)),
    };
    now.current = { name, shown: next };
    setShown(next);
    setProblem("");
    setLoading(false);
  }

  /** Keeps the page for whoever shows it next, here or elsewhere. */
  function keep() {
    if (now.current === null || !scroller.current?.isConnected) return;
    const { view, kept, moment, path } = now.current.shown;
    const position = currentPosition(scroller.current);
    places.current.set(now.current.name, position);
    cache.put(account, path, {
      page: view.page,
      kept,
      position,
      moment,
      at: Date.now(),
    });
  }

  /** Takes away what shows, and keeps nothing of it. */
  function hide() {
    running.current?.abort();
    asking.current?.abort();
    now.current = null;
    places.current.clear();
    setShown(null);
    setLoading(false);
    setGone(true);
  }
  function expire() {
    // A text stays for its author, whom the browser asks before it goes.
    if (hasUnsent(options.part)) setLoading(false);
    else hide();
    tell({ what: "forgotten" });
    options.expired();
  }
  /** Whether an answer is for the reader and the account of the column. */
  const isOurs = (view: View) =>
    view.user?.name === user?.name && view.account?.id === account.id;

  /** Goes where the page is, or loads the document if nobody is logged in. */
  function goTo(to: string | null) {
    if (to === null) expire();
    else options.moved(to);
  }

  async function load(isReload: boolean) {
    running.current?.abort();
    const request = new AbortController();
    const { signal } = request;
    running.current = request;
    const takes = !isReload && anew.current !== path;
    anew.current = null;
    setLoading(true);
    setProblem("");
    try {
      const left = takes ? cache.take(account, path) : undefined;
      if (left) {
        const asksFirst = !cache.isProved();
        if (!asksFirst || (await isUsable(account, signal))) {
          if (signal.aborted) return;
          const view: View = {
            theme: "system",
            user,
            page: left.page,
            account,
            accounts: all,
          };
          enter({ view, moment: left.moment, askedAt: 0 }, left);
          goOn(left, asksFirst);
          return;
        }
        cache.forget(account);
      }
      const { view, moment, askedAt } = await inTurn(
        account.id,
        signal,
        async () => {
          const { moment } = cache;
          const askedAt = performance.now();
          return { view: await fetchView(path, signal), moment, askedAt };
        },
      );
      if (signal.aborted) return;
      // It names nobody, as mikao may not have found out who it is.
      if (view.page.name === "server-error") throw new Error("mikao failed");
      if (isOurs(view)) enter({ view, moment, askedAt });
      else expire();
    } catch (error) {
      if (signal.aborted) return;
      setLoading(false);
      if (error instanceof NeedsDocument) goTo(error.to);
      else setProblem("This could not be loaded.");
    }
  }

  /** Asks how a page is that shows as it was left. */
  function goOn({ page }: Left, isConfirmed: boolean) {
    const request = new AbortController();
    const { signal } = request;
    asking.current = request;

    async function confirm() {
      if (isConfirmed || (await confirmUsable(account, signal))) return;
      if (signal.aborted) return;
      cache.forget(account);
      // The page says what is wrong with the connection.
      now.current = null;
      setShown(null);
      asking.current?.abort();
      void load(true);
    }
    async function renew() {
      const answer = await inTurn(account.id, signal, () =>
        askAgain(cache, { href: path, page, account }, signal),
      );
      if (signal.aborted || now.current === null) return;
      const { loaded, visit } = now.current.shown;
      if (answer.is === "failed") {
        const { problem } = answer;
        change({ loaded: { ...loaded, isAsking: false, problem } });
      } else if (answer.is === "elsewhere") {
        goTo(answer.to);
      } else if (!isOurs(answer.view)) {
        expire();
      } else {
        const { view, moment, askedAt } = answer;
        const { pause } = loaded;
        if (view.page.name === page.name) {
          const goesOn = { ...loadedNow, goesOn: true, askedAt, pause };
          change({ view, moment, loaded: goesOn });
          return;
        }
        cache.remove(account, path);
        change({
          view,
          moment,
          loaded: { ...loadedNow, askedAt },
          visit: visit + 1,
          kept: new Map(),
          position: placeOf(undefined),
        });
      }
    }
    confirm().catch(() => {
      if (!signal.aborted) expire();
    });
    void renew().catch(() => {});
  }

  /** Gets the page anew because the reader wants that. */
  async function refresh() {
    if (now.current === null) return;
    if (now.current.shown.path !== path) {
      // Another page is on its way already.
      void load(false);
      return;
    }
    const { page } = now.current.shown.view;
    running.current?.abort();
    const request = new AbortController();
    const { signal } = request;
    running.current = request;
    let answer: Answer;
    try {
      answer = await askAgain(cache, { href: path, page, account }, signal);
    } catch (error) {
      if (signal.aborted) return; // For another page.
      throw error;
    }
    if (signal.aborted) return;
    if (answer.is === "failed") throw new ApiError("failed", answer.problem);
    if (answer.is === "elsewhere") goTo(answer.to);
    else if (isOurs(answer.view)) enter(answer);
    else expire();
  }

  const latest = useRef({ ...options, load, keep, hide, refresh });
  useLayoutEffect(() => {
    latest.current = { ...options, load, keep, hide, refresh };
  });

  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each page
  useEffect(() => {
    if (!on || isGone) return;
    // Before anything of the next page is there.
    if (now.current !== null) latest.current.keep();
    void latest.current.load(false);
    return () => {
      running.current?.abort();
      asking.current?.abort();
    };
  }, [on, isGone, name, account.id]);
  // The column goes. Whoever shows the page next goes on with it.
  useLayoutEffect(() => () => latest.current.keep(), []);

  // After a logout in any tab, nothing of the account may stay on the screen,
  // but a text that its author may still want to copy.
  useEffect(
    () =>
      listenToAll(({ what }) => {
        const { part, hide } = latest.current;
        if (what === "forgotten" && !hasUnsent(part)) hide();
      }),
    [],
  );

  const visit = shown?.visit;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once a visit
  useLayoutEffect(() => {
    const position = now.current?.shown.position;
    if (position) restorePosition(position, scroller.current);
  }, [visit]);

  const [actions] = useState(() => ({
    reload: () => void latest.current.load(true),
    refresh: () => latest.current.refresh(),
    keep: () => latest.current.keep(),
    /** Whether a path is that of the page which shows, not of one that loads. */
    isHere: (path: string) =>
      latest.current.paths.at(-1) === path &&
      now.current?.shown.path === path &&
      isKept(now.current.shown.view.page),
    /** Stays on the page that shows, whatever is on its way. */
    stay() {
      running.current?.abort();
      setLoading(false);
    },
    /** Has the page of a path load as if it had never been there. */
    forgetNext(path: string) {
      anew.current = path;
    },
  }));
  return { shown, problem, loading, isGone, ...actions };
}
