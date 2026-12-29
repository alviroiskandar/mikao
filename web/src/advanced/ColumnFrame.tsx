import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Columns2,
  Ellipsis,
  ExternalLink,
  GripVertical,
  type LucideIcon,
  Minus,
  Plus,
  Radio,
  Rows2,
  SquarePen,
  SquareSplitHorizontal,
  X,
} from "lucide-react";
import { type PointerEvent, useLayoutEffect, useRef } from "react";

import { Avatar } from "../Avatar";
import { hueOf, useAccounts } from "../accounts";
import { useReady } from "../Form";
import { Address } from "../frame/AccountSwitcher";
import { Popover } from "../frame/Popover";
import { Link } from "../Link";
import type { Account, Column, ColumnLayout, View } from "../pagedata.gen";
import { titleOfView } from "../pages";
import { UnreadMark, useUnreadOf } from "../unread";
import { wordsOf } from "../words";
import {
  add,
  type Change,
  columnFor,
  columnsOf,
  limits,
  move,
  newId,
  remove,
  resize,
  type Side,
  setQuiet,
  stackLeft,
} from "./layout";

/** What a column is for, in words. */
export function titleOfColumn(
  { kind, user }: Pick<Column, "kind" | "user">,
  account: Account,
): string {
  if (kind === "user") return `@${user}`;
  if (kind === "notifications") return "Notifications";
  if (kind === "scheduled") return "Scheduled posts";
  return wordsOf(account).timelines[kind];
}

interface Props {
  column: Column;
  account: Account;
  /** What it shows, once that is known. */
  view: View | undefined;
  /** The address of that. */
  path: string;
  /** Goes back to what it has shown before, if there is anything. */
  back: (() => void) | null;
  write: () => void;
  /** Is called before the page opens elsewhere, which then goes on with it. */
  keep: () => void;
  layout: ColumnLayout;
  /** Moves the column. */
  arrange: (change: Change, says: string) => void;
  change: (change: Change) => void;
  remove: (change: Change) => void;
  /** Is told that the form for a new one is about to open. */
  addBeside: () => void;
  isLive: boolean;
  /** Finds out whether the column is on the screen. */
  observer: IntersectionObserver | null;
  /** Has the page of the column. The server knows none. */
  host: HTMLElement | null;
  grab: (event: PointerEvent<HTMLElement>, id: string) => void;
  /** How the column takes part in moving one. */
  mark: Side | "moving" | null;
}

/**
 * The head of a column and the room for its page. The head always says which
 * account it is, as the colours repeat.
 */
export function ColumnFrame(props: Props) {
  const { column, account, view, path, back, observer, host, layout } = props;
  const { all } = useAccounts();
  const ready = useReady();
  const unread = useUnreadOf([account]);
  const frame = useRef<HTMLElement>(null);
  const room = useRef<HTMLDivElement>(null);
  const { id } = column;

  useLayoutEffect(() => {
    if (host) room.current?.append(host);
  }, [host]);
  useLayoutEffect(() => {
    const { current } = frame;
    if (observer === null || current === null) return;
    observer.observe(current);
    return () => observer.unobserve(current);
  }, [observer]);

  const own = titleOfColumn(column, account);
  const title = view && back ? titleOfView(view) : own;
  const keys: Record<string, Change> = {
    ArrowLeft: move(id, "left"),
    ArrowRight: move(id, "right"),
    ArrowUp: move(id, "up"),
    ArrowDown: move(id, "down"),
  };
  return (
    <section
      ref={frame}
      className={`column share-${column.share} ${hueOf(account, all)} ${props.mark ? `is-${props.mark}` : ""}`}
      data-column={id}
      aria-label={`${title} of ${account.address}`}
    >
      <header className="column-head">
        <button
          type="button"
          className="plain handle"
          disabled={!ready}
          title="Move the column: drag it, or use the arrow keys"
          aria-label={`Move the column ${title} of ${account.address} with the arrow keys`}
          onPointerDown={(event) => props.grab(event, id)}
          onKeyDown={(event) => {
            const edit = keys[event.key];
            if (edit === undefined) return;
            event.preventDefault();
            if (edit(layout) !== layout) {
              props.arrange(edit, "The column was moved.");
            }
          }}
        >
          <GripVertical />
        </button>
        {back && (
          <button
            type="button"
            className="plain"
            aria-label="Back in this column"
            title="Back in this column"
            onClick={back}
          >
            <ArrowLeft />
          </button>
        )}
        <span className="account">
          <Avatar url={account.avatarUrl} />
          <span className="names">
            <Address address={account.address} />{" "}
            <small>
              <bdi>{title}</bdi>
              {column.kind === "notifications" && !back && (
                <>
                  {" "}
                  <UnreadMark count={unread} />
                </>
              )}
            </small>
          </span>
        </span>
        {account.can.write && account.state === "active" && (
          <button
            type="button"
            className="plain"
            disabled={!ready}
            aria-label={`Write as ${account.address}`}
            title={`Write as ${account.address}`}
            onClick={props.write}
          >
            <SquarePen />
          </button>
        )}
        <Menu {...props} title={title} ready={ready} />
      </header>
      <div ref={room} className="column-room">
        {host === null && (
          <p className="nothing">
            <Link className="button" href={path}>
              <ExternalLink />
              {`Open ${own}`}
            </Link>
          </p>
        )}
      </div>
    </section>
  );
}

/** Puts the menu below its button. Small screens have it at the bottom. */
function placeMenu(menu: HTMLElement, button: HTMLElement | null) {
  const { style } = menu;
  style.inset = "";
  if (button === null || innerWidth < 700) return;
  const { bottom, right } = button.getBoundingClientRect();
  const top = Math.max(Math.min(bottom + 4, innerHeight - 480), 8);
  const left = Math.max(right - 320, 8);
  style.inset = `${top}px auto auto ${left}px`;
}

function Menu(props: Props & { title: string; ready: boolean }) {
  const { column, account, layout, path, title, ready } = props;
  const { id } = column;
  const button = useRef<HTMLButtonElement>(null);
  const isQuiet = layout.quiet.includes(account.id);
  const place = layout.places.find(({ columns }) =>
    columns.some((other) => other.id === id),
  );
  const width = place?.width ?? limits.width.min;
  const page = columnFor(path.slice(`/a/${account.address}`.length));
  const isFull = columnsOf(layout).length >= limits.columns;
  const pinned = props.back && !isFull && page;

  /** An entry that is left out if it would do nothing. */
  function item(label: string, Icon: LucideIcon, edit: Change, wide = false) {
    if (edit(layout) === layout) return null;
    return (
      <button
        type="button"
        className={`menu-item ${wide ? "wide-only" : ""}`}
        onClick={(event) => {
          event.currentTarget
            .closest<HTMLElement>("[popover]")
            ?.hidePopover?.();
          props.arrange(edit, "The column was moved.");
        }}
      >
        <Icon />
        {label}
      </button>
    );
  }
  const isStacked = (place?.columns.length ?? 0) > 1;
  return (
    <>
      <button
        ref={button}
        type="button"
        className="plain"
        disabled={!ready}
        popoverTarget={`menu-${id}`}
        aria-label={`Menu of the column ${title} of ${account.address}`}
      >
        <Ellipsis />
      </button>
      <Popover
        id={`menu-${id}`}
        className="sheet column-menu"
        aria-label={`Column ${title}`}
        onBeforeToggle={(event) => {
          if (event.newState === "open") {
            placeMenu(event.currentTarget, button.current);
          }
        }}
      >
        <Link className="menu-item" href={path} onClick={props.keep}>
          <ExternalLink />
          Open as a page
        </Link>
        {pinned && (
          <button
            type="button"
            className="menu-item"
            onClick={(event) => {
              event.currentTarget
                .closest<HTMLElement>("[popover]")
                ?.hidePopover?.();
              const made = {
                id: newId(layout),
                connection: account.id,
                ...pinned,
              };
              props.arrange(add(made, id), "The column was added.");
            }}
          >
            <Columns2 />
            Keep this in a column of its own
          </button>
        )}
        {item(
          isStacked ? "Move out to the left" : "Move left",
          ArrowLeft,
          move(id, "left"),
        )}
        {item(
          isStacked ? "Move out to the right" : "Move right",
          ArrowRight,
          move(id, "right"),
        )}
        {item("Move up", ArrowUp, move(id, "up"))}
        {item("Move down", ArrowDown, move(id, "down"))}
        {item("Put below the one at the left", Rows2, stackLeft(id), true)}
        <fieldset className="column-width wide-only">
          <legend>Width: {width} pixels</legend>
          <button
            type="button"
            disabled={width <= limits.width.min}
            onClick={() => props.change(resize(id, width - limits.width.step))}
          >
            <Minus />
            Narrower
          </button>
          <button
            type="button"
            disabled={width >= limits.width.max}
            onClick={() => props.change(resize(id, width + limits.width.step))}
          >
            <Plus />
            Wider
          </button>
        </fieldset>
        {account.can.live && (
          <label className="menu-item switch">
            <Radio />
            <span>
              Live updates of {account.address}
              {account.can.showsOnline && (
                <small>
                  {" "}
                  Its server shows the account as online meanwhile.
                </small>
              )}
            </span>
            <input
              type="checkbox"
              autoComplete="off"
              checked={!isQuiet}
              onChange={(event) =>
                props.change(setQuiet(account.id, !event.target.checked))
              }
            />
          </label>
        )}
        <button
          type="button"
          className="menu-item"
          popoverTarget="add-column"
          disabled={isFull}
          onClick={props.addBeside}
        >
          <SquareSplitHorizontal />
          Add a column beside it
        </button>
        <button
          type="button"
          className="menu-item bad-button"
          onClick={() => props.remove(remove(id))}
        >
          <X />
          Remove the column
        </button>
      </Popover>
    </>
  );
}
