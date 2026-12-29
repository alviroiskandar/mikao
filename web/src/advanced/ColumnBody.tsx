import { RefreshCw } from "lucide-react";
import {
  type RefObject,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
} from "react";

import { AccountsContext, accountPath, useAccounts } from "../accounts";
import { Problem } from "../Form";
import { KeptContext } from "../kept";
import { NavigationProvider, ReaderContext, useNavigate } from "../Link";
import { StreamContext } from "../live/context";
import type { Stream } from "../live/stream";
import { AccountPath } from "../notes/account";
import { NoteChanges } from "../notes/changes";
import type { Account, View } from "../pagedata.gen";
import { PageContent } from "../pages";
import { ScrollerContext } from "../position";
import { Time } from "../Time";
import { mayLeave, PartContext } from "../unsent";
import { useColumnPage } from "./useColumnPage";

interface Props {
  account: Account;
  /** The pages of the column, of which the last one shows. */
  paths: string[];
  /** Whether to load anything. */
  on: boolean;
  /** The stream of the account, or none if it is not live. */
  stream: Stream;
  isLive: boolean;
  scroller: RefObject<HTMLElement | null>;
  /** Is told what shows, for the head of the column. */
  loaded: (view: View) => void;
  /** Shows another page of the account. */
  go: (path: string) => void;
  /** Says that the page has another address. */
  moved: (path: string) => void;
  /** What unsent text in the column belongs to. */
  part: object;
}

/** The path and query of an address of mikao. */
const pathIn = (href: string) => {
  const url = new URL(href, location.href);
  return url.pathname + url.search;
};

/**
 * What a column shows: a page of its account, as if there were no other. Every
 * component of the page finds in its context what belongs to the column.
 */
export function ColumnBody(props: Props) {
  const { account, paths, on, stream, isLive, scroller, part } = props;
  const { all } = useAccounts();
  const reader = useContext(ReaderContext);
  const page = useNavigate();
  const base = accountPath(account);
  const { shown, problem, loading, reload, settle } = useColumnPage({
    account,
    user: reader?.name ?? "",
    paths,
    on,
    scroller,
    moved(path) {
      if (path.startsWith(`${base}/`)) props.moved(path);
      else page.leave(path);
    },
    expired: () => page.leave(location.href),
  });

  const latest = useRef({ ...props, page });
  useEffect(() => {
    latest.current = { ...props, page };
  });
  const navigation = useMemo(
    () => ({
      navigate(href: string) {
        const { go, part, page } = latest.current;
        const path = pathIn(href);
        // The account of a column never changes. All else is a page.
        if (!path.startsWith(`${base}/`)) page.navigate(href);
        else if (mayLeave(part)) go(path);
      },
      reload,
      leave: (href: string) => latest.current.page.leave(href),
    }),
    [base, reload],
  );

  const view = shown?.view;
  useLayoutEffect(() => {
    if (view) latest.current.loaded(view);
  }, [view]);
  const visit = shown?.visit;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once a visit
  useLayoutEffect(settle, [visit, settle]);

  const accounts = useMemo(() => {
    const current = view?.account ?? account;
    // Without a stream here, lists must not wait for one.
    const can = { ...current.can, live: isLive };
    return { current: { ...current, can }, all };
  }, [view, account, all, isLive]);
  // The same element, so that arranging columns does not render all of their
  // notes again.
  const content = useMemo(
    () =>
      shown && (
        <KeptContext value={shown.kept}>
          <NoteChanges key={shown.visit} page={shown.view.page}>
            <div className={`column-page of-${shown.view.page.name}`}>
              <PageContent page={shown.view.page} />
            </div>
          </NoteChanges>
        </KeptContext>
      ),
    [shown],
  );
  const isFirst =
    view?.page.name === "timeline" || view?.page.name === "notifications"
      ? view.page.data.first
      : false;
  const isStill = shown !== null && isFirst && !isLive;
  return (
    <AccountsContext value={accounts}>
      <AccountPath value={base}>
        <StreamContext value={stream}>
          <ScrollerContext value={scroller}>
            <PartContext value={part}>
              <NavigationProvider value={navigation}>
                <div
                  className={`column-content ${isStill ? "is-still" : ""}`}
                  aria-busy={loading}
                >
                  {problem && (
                    <div className="nothing">
                      <Problem text={problem} />
                      <button type="button" onClick={reload}>
                        <RefreshCw />
                        Try again
                      </button>
                    </div>
                  )}
                  {!shown && !problem && <p role="status">Loading...</p>}
                  {isStill && (
                    <div className="column-still">
                      <span>
                        Does not update by itself. Loaded{" "}
                        <Time value={shown.loadedAt} />.
                      </span>
                      <button type="button" onClick={reload}>
                        <RefreshCw />
                        Look again
                      </button>
                    </div>
                  )}
                  {content}
                </div>
              </NavigationProvider>
            </PartContext>
          </ScrollerContext>
        </StreamContext>
      </AccountPath>
    </AccountsContext>
  );
}
