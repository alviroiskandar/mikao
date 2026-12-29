import { ChevronDown, ChevronRight, Folder, Shapes } from "lucide-react";
import {
  type RefObject,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import { ApiError, sendAs } from "../api";
import { Problem } from "../Form";
import type { Account, Emoji, EmojiList } from "../pagedata.gen";
import {
  type Choice,
  choiceOf,
  common,
  foldersOf,
  type Row,
  recentChoices,
  rowsOfChoices,
  rowsOfFolders,
  search as searchFor,
} from "./choices";
import { CustomEmoji } from "./Emoji";
import { Overlay } from "./Overlay";
import { recentEmojis } from "./recent";
import "./picker.css";

/**
 * The custom emoji of each account's server, for as long as the document
 * lives. They can be thousands, so they are asked for only when somebody
 * wants to choose one.
 */
const lists = new Map<string, Promise<Emoji[]>>();

function customEmojis(account: Account): Promise<Emoji[]> {
  const known = lists.get(account.id);
  if (known) return known;
  const asked = sendAs<EmojiList>(account, "GET", "/emojis").then(
    ({ items }) => items,
  );
  lists.set(account.id, asked);
  asked.catch(() => lists.delete(account.id));
  return asked;
}

/** The folders that were left open, for each account. */
const opened = new Map<string, ReadonlySet<string>>();
const none: ReadonlySet<string> = new Set();

/** In pixels, as in picker.css. */
const rowHeight = 44;
const maxHeight = 480;

interface Props {
  account: Account;
  title: string;
  /** Leaves out custom emoji that cannot be used here. */
  accepts?: (emoji: Emoji) => boolean;
  /** Gets an emoji or ":name:", and the URL of a custom one. */
  pick: (text: string, url: string) => void;
  close: () => void;
  /** Gets the focus afterwards, if not what opened the picker. */
  next?: RefObject<HTMLElement | null>;
}

/**
 * Offers common emoji and those of the account's server, over the page. It
 * stays open until it is closed.
 */
export function EmojiPicker({
  account,
  title,
  accepts,
  pick,
  close,
  next,
}: Props) {
  const [emojis, setEmojis] = useState<Emoji[] | null>(null);
  // As it was when the picker opened, so that nothing moves in it.
  const [recent, setRecent] = useState<string[]>([]);
  const [error, setError] = useState("");
  /** What was chosen so far, as the picker may cover the text. */
  const [picked, setPicked] = useState<string[]>([]);
  const [text, setText] = useState("");
  const [open, setOpen] = useState(() => opened.get(account.id) ?? none);
  const [scrolled, setScrolled] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);

  useEffect(() => {
    // On a phone, the keyboard would cover half of the emoji.
    if (!window.matchMedia?.("(pointer: coarse)").matches) {
      field.current?.focus({ preventScroll: true });
    }
    let gone = false;
    customEmojis(account).then(
      (emojis) => gone || setEmojis(emojis),
      (caught) => {
        if (gone) return;
        setError(
          caught instanceof ApiError ? caught.message : "That did not work.",
        );
      },
    );
    recentEmojis(account).then((recent) => gone || setRecent(recent));
    return () => {
      gone = true;
    };
  }, [account]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: accepts is made anew each time, but always the same for a note
  const custom = useMemo(
    () => (emojis ?? []).filter(accepts ?? (() => true)).map(choiceOf),
    [emojis],
  );
  const folders = useMemo(
    () => ({
      custom: foldersOf("custom", custom),
      common: foldersOf("common", common),
    }),
    [custom],
  );
  const wanted = useDeferredValue(text);
  const found = useMemo(
    () => (wanted.trim() ? searchFor([...custom, ...common], wanted) : null),
    [custom, wanted],
  );
  const rows = useMemo<Row[]>(
    () =>
      found
        ? rowsOfChoices(found)
        : [
            {
              kind: "title",
              name: recent.length > 0 ? "Recently used" : "Often used",
            },
            ...rowsOfChoices(recentChoices(recent, custom)),
            ...(folders.custom.length > 0
              ? [
                  { kind: "title", name: "Custom emoji" } as const,
                  ...rowsOfFolders(folders.custom, open),
                ]
              : []),
            { kind: "title", name: "Emoji" },
            ...rowsOfFolders(folders.common, open),
          ],
    [found, custom, recent, folders, open],
  );

  function toggle(path: string) {
    const now = new Set(open);
    if (!now.delete(path)) now.add(path);
    opened.set(account.id, now);
    setOpen(now);
  }
  function choose({ text, url }: Choice) {
    setPicked((last) => [...last, text].slice(-8));
    pick(text, url);
  }

  // Only what shows is in the page, and a bit around it.
  const first = Math.max(Math.floor(scrolled / rowHeight) - 2, 0);
  const shown = rows.slice(first, first + Math.ceil(maxHeight / rowHeight) + 4);
  return (
    <Overlay title={title} closed={close} next={next} beside>
      <div
        ref={list}
        className="emoji-list"
        onScroll={(event) => setScrolled(event.currentTarget.scrollTop)}
      >
        <div style={{ height: rows.length * rowHeight }}>
          <div style={{ transform: `translateY(${first * rowHeight}px)` }}>
            {shown.map((row, index) => (
              <Line
                key={row.kind === "folder" ? row.folder.path : first + index}
                row={row}
                toggle={toggle}
                choose={choose}
              />
            ))}
          </div>
        </div>
      </div>
      <div className="emoji-search">
        {emojis === null && error === "" && (
          <p className="muted" role="status">
            Loading the emoji of the server...
          </p>
        )}
        {error && <Problem text={error} />}
        <p role="status">{picked.length > 0 && `Added ${picked.join(" ")}`}</p>
        {found?.length === 0 && (
          <p className="muted">There is no such emoji.</p>
        )}
        <label>
          <span className="visually-hidden">Search</span>
          <input
            ref={field}
            type="search"
            value={text}
            placeholder="Search"
            autoComplete="off"
            autoCapitalize="none"
            onChange={(event) => {
              setText(event.target.value);
              setScrolled(0);
              list.current?.scrollTo?.(0, 0);
            }}
            onKeyDown={(event) => {
              if (event.key !== "Enter" || event.nativeEvent.isComposing) {
                return;
              }
              // It would send the note around it.
              event.preventDefault();
              const [best] = found ?? [];
              if (best && wanted === text) choose(best);
            }}
          />
        </label>
      </div>
    </Overlay>
  );
}

interface LineProps {
  row: Row;
  toggle: (path: string) => void;
  choose: (choice: Choice) => void;
}

function Line({ row, toggle, choose }: LineProps) {
  switch (row.kind) {
    case "title":
      return <h3 className="emoji-title">{row.name}</h3>;
    case "folder": {
      const { name, path, folders, choices } = row.folder;
      return (
        <button
          type="button"
          className={`emoji-folder depth-${row.depth}`}
          aria-expanded={row.open}
          onClick={() => toggle(path)}
        >
          {row.open ? <ChevronDown /> : <ChevronRight />}
          <span className="name">{name}</span>
          {folders.length > 0 && (
            <small>
              <Folder />
              {folders.length}
              <span className="visually-hidden"> categories</span>
            </small>
          )}
          {choices.length > 0 && (
            <small>
              <Shapes />
              {choices.length}
              <span className="visually-hidden"> emoji</span>
            </small>
          )}
        </button>
      );
    }
    case "choices":
      return (
        <div className="emoji-row">
          {row.choices.map((choice) => (
            <Sign key={choice.text} choice={choice} choose={choose} />
          ))}
        </div>
      );
  }
}

type SignProps = Pick<LineProps, "choose"> & { choice: Choice };

function Sign({ choice, choose }: SignProps) {
  const { text, url, words } = choice;
  const name = words === text ? text : `${text} ${words}`;
  return (
    <button
      type="button"
      title={url ? text : words}
      aria-label={url ? text : name}
      onClick={() => choose(choice)}
    >
      {url ? (
        <CustomEmoji name={text.slice(1, -1)} url={url} />
      ) : (
        <span className="emoji-sign">{text}</span>
      )}
    </button>
  );
}
