import { SmilePlus } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import { accountApi } from "../accounts";
import { ApiError, send } from "../api";
import { Problem } from "../Form";
import type { Account, Emoji, EmojiList } from "../pagedata.gen";
import { CustomEmoji } from "./Emoji";
import { unicodeEmojis } from "./unicode";
import "./composer.css";

/**
 * The custom emoji of each account's server, for as long as the document
 * lives. They can be thousands, so they are asked for only when somebody
 * wants to choose one.
 */
const lists = new Map<string, Promise<Emoji[]>>();

function customEmojis(account: Account): Promise<Emoji[]> {
  const known = lists.get(account.id);
  if (known) return known;
  const asked = send<EmojiList>("GET", `${accountApi(account)}/emojis`).then(
    ({ items }) => items,
  );
  lists.set(account.id, asked);
  asked.catch(() => lists.delete(account.id));
  return asked;
}

interface Choice {
  /** An emoji, or ":name:". */
  text: string;
  url: string;
  category: string;
  /** In lower case. */
  words: string;
}

const common: Choice[] = unicodeEmojis.map(({ emoji, words, category }) => ({
  text: emoji,
  url: "",
  category,
  words,
}));

const choiceOf = ({ name, url, category = "", aliases = [] }: Emoji) => ({
  text: `:${name}:`,
  url,
  category: category || "Other emoji of the server",
  words: [name, ...aliases].join(" ").toLowerCase(),
});

const columns = 7;
/** In pixels, as in composer.css. */
const rowHeight = 40;
const height = 280;

/** A line of the list: the name of a category, or some emoji. */
type Row = string | Choice[];

export function rowsOf(choices: Choice[]): Row[] {
  const categories = new Map<string, Choice[]>();
  for (const choice of choices) {
    const same = categories.get(choice.category);
    if (same) same.push(choice);
    else categories.set(choice.category, [choice]);
  }
  const rows: Row[] = [];
  for (const [category, members] of categories) {
    rows.push(category);
    for (let i = 0; i < members.length; i += columns) {
      rows.push(members.slice(i, i + columns));
    }
  }
  return rows;
}

interface Props {
  account: Account;
  /** Leaves out custom emoji that cannot be used here. */
  accepts?: (emoji: Emoji) => boolean;
  /** Gets an emoji or ":name:", and the URL of a custom one. */
  pick: (text: string, url: string) => void;
}

/** Offers common emoji and those of the account's server. */
export function EmojiPicker({ account, accepts, pick }: Props) {
  const [custom, setCustom] = useState<Emoji[] | null>(null);
  const [error, setError] = useState("");
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState("");
  const [scrolled, setScrolled] = useState(0);
  const list = useRef<HTMLDivElement>(null);
  const field = useRef<HTMLInputElement>(null);

  useEffect(() => {
    field.current?.focus({ preventScroll: true });
    let gone = false;
    customEmojis(account).then(
      (emojis) => gone || setCustom(emojis),
      (caught) => {
        if (gone) return;
        setError(
          caught instanceof ApiError ? caught.message : "That did not work.",
        );
      },
    );
    return () => {
      gone = true;
    };
  }, [account]);

  // biome-ignore lint/correctness/useExhaustiveDependencies: accepts is made anew each time, but always the same for a note
  const choices = useMemo(
    () => [
      ...common,
      ...(custom ?? []).filter(accepts ?? (() => true)).map(choiceOf),
    ],
    [custom],
  );
  const categories = useMemo(
    () => [...new Set(choices.map(({ category }) => category))],
    [choices],
  );
  const rows = useMemo(() => {
    const words = search
      .toLowerCase()
      .split(/[\s:]+/)
      .filter(Boolean);
    return rowsOf(
      choices.filter(
        (choice) =>
          (category === "" || choice.category === category) &&
          words.every((word) => choice.words.includes(word)),
      ),
    );
  }, [choices, category, search]);

  function startAgain() {
    setScrolled(0);
    list.current?.scrollTo?.(0, 0);
  }

  // Only what shows is in the page, and a bit around it.
  const first = Math.max(Math.floor(scrolled / rowHeight) - 2, 0);
  const shown = rows.slice(first, first + Math.ceil(height / rowHeight) + 4);
  return (
    <fieldset className="emoji-picker">
      <legend className="box-title">
        <SmilePlus />
        Emoji
      </legend>
      <div className="actions">
        <label className="field">
          <span>Search</span>
          <input
            ref={field}
            type="search"
            value={search}
            autoComplete="off"
            onChange={(event) => {
              setSearch(event.target.value);
              startAgain();
            }}
            onKeyDown={(event) => {
              // It would send the note around it.
              if (event.key === "Enter") event.preventDefault();
            }}
          />
        </label>
        <label className="field">
          <span>Category</span>
          <select
            value={category}
            onChange={(event) => {
              setCategory(event.target.value);
              startAgain();
            }}
          >
            <option value="">All</option>
            {categories.map((name) => (
              <option key={name}>{name}</option>
            ))}
          </select>
        </label>
      </div>
      {custom === null && error === "" && (
        <p className="muted" role="status">
          Loading the emoji of the server...
        </p>
      )}
      {error && <Problem text={error} />}
      {rows.length === 0 && <p className="muted">There is no such emoji.</p>}
      <div
        ref={list}
        className="emoji-list"
        onScroll={(event) => setScrolled(event.currentTarget.scrollTop)}
      >
        <div style={{ height: rows.length * rowHeight }}>
          <div style={{ transform: `translateY(${first * rowHeight}px)` }}>
            {shown.map((row, index) =>
              typeof row === "string" ? (
                <div key={`category ${row}`} className="emoji-category">
                  {row}
                </div>
              ) : (
                // biome-ignore lint/suspicious/noArrayIndexKey: a row has nothing else
                <div key={first + index} className="emoji-row">
                  {row.map(({ text, url, words }) => (
                    <button
                      key={text}
                      type="button"
                      title={url ? text : words}
                      aria-label={url ? text : `${text} ${words}`}
                      onClick={() => pick(text, url)}
                    >
                      {url ? (
                        <CustomEmoji name={text.slice(1, -1)} url={url} />
                      ) : (
                        text
                      )}
                    </button>
                  ))}
                </div>
              ),
            )}
          </div>
        </div>
      </div>
    </fieldset>
  );
}
