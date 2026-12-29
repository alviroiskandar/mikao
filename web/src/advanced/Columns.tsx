import { Plus, RefreshCw, Undo2 } from "lucide-react";
import {
  Fragment,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { createPortal } from "react-dom";

import { accountPath, useAccounts } from "../accounts";
import { Problem, useReady } from "../Form";
import { Stream } from "../live/stream";
import type { Account, Column, Columns as Data, View } from "../pagedata.gen";
import { currentPosition, type Position, restorePosition } from "../position";
import { mayLeave } from "../unsent";
import { AddColumn } from "./AddColumn";
import { ColumnBody } from "./ColumnBody";
import { ColumnFrame } from "./ColumnFrame";
import { Divider } from "./Divider";
import { type Change, columnFor, columnsOf, limits, setUser } from "./layout";
import { useOnScreen, useTrails } from "./places";
import { Strip } from "./Strip";
import { useDrag } from "./useDrag";
import { useLayout } from "./useLayout";
import { useStreams } from "./useStreams";
// Named here so that it stays in front of the styles that this shares with the
// first script. It would move behind them otherwise, also in simple mode.
import "../frame/frame.css";
import "./columns.css";

/** What belongs to a column for as long as it is there. */
interface Held {
  /**
   * What the column shows is in this element, which moves along with it. If
   * React made it anew in another place, a text or an upload would be lost.
   */
  host: HTMLElement;
  scroller: { current: HTMLElement | null };
  part: object;
  /** Keeps the page that the column shows for others. */
  keep: () => void;
}

/** For columns that get nothing by themselves. */
const still = new Stream();

/** Several accounts at once, each in columns of its own. */
export function Columns({ data }: { data: Data }) {
  const { all } = useAccounts();
  const ready = useReady();
  const held = useRef(new Map<string, Held>());
  // An element that moves in the document forgets how far it was scrolled.
  const positions = useRef(new Map<string, Position>());
  const { layout, change, tryOut, problem, retry, undo } = useLayout(
    data.layout,
    () => {
      for (const [id, { scroller }] of held.current) {
        if (scroller.current) {
          positions.current.set(id, currentPosition(scroller.current));
        }
      }
    },
  );
  const trails = useTrails();
  const { now, ever, observer } = useOnScreen();
  const [views, setViews] = useState<ReadonlyMap<string, View>>(new Map());
  const [said, setSaid] = useState("");
  const strip = useRef<HTMLDivElement>(null);

  const accountOf = (column: Column) =>
    all.find(({ id }) => id === column.connection);
  const shown = columnsOf(layout).flatMap((column) => {
    const account = accountOf(column);
    return account ? [{ column, account }] : [];
  });

  function holdOf(id: string): Held {
    const known = held.current.get(id);
    if (known) return known;
    const host = document.createElement("div");
    host.className = "column-host";
    const made: Held = {
      host,
      scroller: { current: null },
      part: {},
      keep() {},
    };
    held.current.set(id, made);
    return made;
  }

  const isLoud = ({ id, state, can }: Account) =>
    state === "active" && can.live && !layout.quiet.includes(id);
  const streams = useStreams(
    all,
    shown
      .filter(({ column, account }) => ever.has(column.id) && isLoud(account))
      .map(({ account }) => account.id),
    new Set(
      shown
        .filter(({ column }) => now.has(column.id))
        .map(({ account }) => account.id),
    ),
  );

  function arrange(edit: Change, says = "") {
    if (says && edit(layout) !== layout) setSaid(says);
    change(edit);
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: once arranged
  useLayoutEffect(() => {
    for (const [id, position] of positions.current) {
      const scroller = held.current.get(id)?.scroller.current;
      if (scroller) restorePosition(position, scroller);
    }
    positions.current.clear();
  }, [layout]);

  // Whoever is on the way to a column shall find it.
  const wanted = useRef<string | null>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: once arranged
  useEffect(() => {
    if (wanted.current === null) return;
    const column = strip.current?.querySelector<HTMLElement>(
      `[data-column="${wanted.current}"]`,
    );
    wanted.current = null;
    column?.scrollIntoView({ inline: "nearest", block: "nearest" });
    column?.querySelector<HTMLElement>("button")?.focus();
  }, [layout]);

  const drag = useDrag(strip, layout, (edit, id) => {
    wanted.current = id;
    arrange(edit, "The column was moved.");
  });
  const [beside, setBeside] = useState<string | undefined>();

  const loaded = useCallback(
    (id: string, view: View) => setViews((last) => new Map(last).set(id, view)),
    [],
  );

  const isFull = shown.length >= limits.columns;
  return (
    <>
      {/* In front of the rest, so that these end while they are still in the
          document, and can tell their places. */}
      {ready &&
        shown.map(({ column, account }) => {
          const { id } = column;
          const { host, scroller, part } = holdOf(id);
          const stream = streams.get(account.id);
          return createPortal(
            <section
              className="column-scroller"
              // It takes the focus, so that keys scroll it.
              // biome-ignore lint/a11y/noNoninteractiveTabindex: see above
              tabIndex={0}
              aria-label="Content"
              // Never a function: a new one each time would leave it empty while
              // the page in it settles.
              ref={scroller}
            >
              <ColumnBody
                account={account}
                paths={trails.pathsOf(column, account)}
                on={ever.has(id)}
                stream={stream ?? still}
                isLive={stream !== undefined}
                scroller={scroller}
                part={part}
                keeper={(keep) => {
                  holdOf(id).keep = keep;
                }}
                loaded={(view) => loaded(id, view)}
                go={(path) => trails.go(id, path)}
                moved={(path) => {
                  const page = columnFor(
                    path.slice(accountPath(account).length),
                  );
                  // What the column is for is no step that one could go back.
                  const isFirst = trails.pathsOf(column, account).length === 1;
                  if (isFirst && page?.kind === "user") {
                    arrange(setUser(id, page.user));
                  } else trails.moved(id, path);
                }}
              />
            </section>,
            host,
            id,
          );
        })}
      <h1 className="visually-hidden">Your columns</h1>
      <p role="status" className="visually-hidden">
        {said}
      </p>
      {problem && (
        <div className="notice columns-problem">
          <Problem text={`Your columns could not be stored. ${problem}`} />
          <div className="actions">
            <button type="button" onClick={retry}>
              <RefreshCw />
              Try again
            </button>
            <button type="button" onClick={undo}>
              <Undo2 />
              Undo
            </button>
          </div>
        </div>
      )}
      <div className="columns" ref={strip}>
        {layout.places.map((place) => {
          const columns = place.columns.filter(accountOf);
          const [first] = columns;
          if (!first) return null;
          return (
            <Fragment key={first.id}>
              <div className={`place w-${place.width}`}>
                {columns.map((column, row) => {
                  const account = accountOf(column) as Account;
                  const { id } = column;
                  const paths = trails.pathsOf(column, account);
                  const below = columns[row + 1];
                  return (
                    <Fragment key={id}>
                      <ColumnFrame
                        column={column}
                        account={account}
                        view={views.get(id)}
                        path={paths.at(-1) as string}
                        back={
                          paths.length > 1
                            ? () => {
                                if (mayLeave(holdOf(id).part)) trails.back(id);
                              }
                            : null
                        }
                        keep={() => holdOf(id).keep()}
                        write={() => {
                          const path = `/a/${account.address}/compose`;
                          // One draft is not to be open twice.
                          const open = shown.find(
                            (other) =>
                              other.account.id === account.id &&
                              trails.pathsOf(other.column, account).at(-1) ===
                                path,
                          );
                          const target = open?.column.id ?? id;
                          if (!open && mayLeave(holdOf(id).part)) {
                            trails.go(id, path);
                          }
                          const { scroller, host } = holdOf(target);
                          host.scrollIntoView({
                            inline: "nearest",
                            block: "nearest",
                          });
                          scroller.current?.focus();
                        }}
                        layout={layout}
                        arrange={(edit, says) => {
                          wanted.current = id;
                          arrange(edit, says);
                        }}
                        change={arrange}
                        remove={(edit) => {
                          if (!mayLeave(holdOf(id).part)) return;
                          held.current.delete(id);
                          arrange(edit, "The column was removed.");
                        }}
                        addBeside={() => setBeside(id)}
                        isLive={streams.has(account.id)}
                        observer={observer}
                        host={ready ? holdOf(id).host : null}
                        grab={drag.grab}
                        mark={drag.markOf(id)}
                      />
                      {below && (
                        <Divider
                          kind="height"
                          column={column}
                          below={below}
                          title={`Height of the column of ${account.address}`}
                          change={arrange}
                          tryOut={tryOut}
                        />
                      )}
                    </Fragment>
                  );
                })}
              </div>
              <Divider
                kind="width"
                column={first}
                width={place.width}
                title={`Width of the column of ${accountOf(first)?.address}`}
                change={arrange}
                tryOut={tryOut}
              />
            </Fragment>
          );
        })}
        <div className="columns-end">
          {shown.length === 0 && (
            <p>
              Here you can have several accounts side by side, each in columns
              of its own.
            </p>
          )}
          {isFull ? (
            <p className="muted">There is no room for more columns.</p>
          ) : (
            <button
              type="button"
              className={shown.length === 0 ? "main-button" : ""}
              popoverTarget="add-column"
              disabled={!ready}
            >
              <Plus />
              Add a column
            </button>
          )}
        </div>
      </div>
      <Strip columns={shown} now={now} strip={strip} />
      <AddColumn
        layout={layout}
        after={beside}
        closed={() => setBeside(undefined)}
        add={(edit, id) => {
          wanted.current = id;
          arrange(edit, "The column was added.");
        }}
      />
    </>
  );
}
