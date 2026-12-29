import {
  type KeyboardEvent,
  type ReactNode,
  type RefObject,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { Avatar } from "../Avatar";
import { sendAs } from "../api";
import type { Account, MisskeyUser, Suggestions } from "../pagedata.gen";
import { acct } from "./account";
import { caretOf } from "./caret";
import { PlainMfm } from "./Mfm";
import { type Begun, nameAt } from "./nameAt";
import "./suggestions.css";

export const times = {
  /** How long to wait for the next sign before asking. */
  pause: 200,
  /** How long an answer counts. */
  kept: 60_000,
};
const max = 8;

const answers = new Map<string, { at: number; users: MisskeyUser[] }>();

async function ask(account: Account, name: string): Promise<MisskeyUser[]> {
  const key = `${account.id} ${name.toLowerCase()}`;
  const known = answers.get(key);
  if (known && Date.now() - known.at < times.kept) return known.users;
  const path = `/suggestions?name=${encodeURIComponent(name)}`;
  const { items } = await sendAs<Suggestions>(account, "GET", path);
  if (answers.size > 200) answers.clear();
  answers.set(key, { at: Date.now(), users: items });
  return items;
}

const fits = ({ username, host, name }: MisskeyUser, typed: string) =>
  `${username}@${host}`.toLowerCase().startsWith(typed) ||
  (typed !== "" && name.toLowerCase().startsWith(typed));

interface Options {
  account: Account;
  field: RefObject<HTMLTextAreaElement | null>;
  /** Those whom the page knows, who come first. */
  known: MisskeyUser[];
  /** Whether names need the host in any case: for several servers. */
  withHost: boolean;
  change: (text: string) => void;
}

/**
 * Suggests users while somebody types a name after "@". Returns what the field
 * needs, and the list, which the field keeps the focus from.
 */
export function useSuggestions(options: Options) {
  const { account, field, known, withHost, change } = options;
  const [begun, setBegun] = useState<Begun | null>(null);
  const [found, setFound] = useState<MisskeyUser[]>([]);
  const [active, setActive] = useState(0);
  /** Where the "@" is whose list was closed. */
  const closed = useRef(-1);
  const list = useRef<HTMLUListElement>(null);
  const id = useId();
  const name = begun?.name;

  // Only the last question counts, and a failure is no concern of a writer.
  useEffect(() => {
    setFound([]);
    if (!name) return;
    let gone = false;
    const timer = setTimeout(() => {
      ask(account, name).then(
        (users) => gone || setFound(users),
        () => {},
      );
    }, times.pause);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [account, name]);

  const typed = name?.toLowerCase() ?? "";
  const first = begun
    ? known.filter(
        (user, index) =>
          fits(user, typed) &&
          known.findIndex(({ id }) => id === user.id) === index,
      )
    : [];
  const all = [
    ...first,
    ...found.filter(({ id }) => !first.some((user) => user.id === id)),
  ];
  // Whoever has written a whole name means that one.
  const isExact = ({ username, host }: MisskeyUser) =>
    acct(username, host).toLowerCase() === typed;
  const users = [
    ...all.filter(isExact),
    ...all.filter((user) => !isExact(user)),
  ].slice(0, max);
  const isOpen = begun !== null && users.length > 0;
  const chosen = Math.min(active, users.length - 1);

  /** Looks again at what stands before the cursor. */
  function look(isComposing = false) {
    const { current } = field;
    const cursor = current?.selectionStart ?? 0;
    const now =
      current && !isComposing && cursor === current.selectionEnd
        ? nameAt(
            current.value,
            cursor,
            account.can.namesRecipients ? "mastodon" : "misskey",
          )
        : null;
    if (now === null) closed.current = -1;
    const next = now?.from === closed.current ? null : now;
    if (next?.name !== name || next?.from !== begun?.from) setActive(0);
    setBegun(next);
  }

  function write({ username, host }: MisskeyUser) {
    const { current } = field;
    if (current === null || begun === null) return;
    const own = account.address.slice(account.address.lastIndexOf("@") + 1);
    const full = `@${acct(username, host || (withHost ? own : ""))}`;
    const rest = current.value.slice(begun.to);
    const before = current.value.slice(0, begun.from);
    const space = /^\s/.test(rest) ? "" : " ";
    change(before + full + space + rest);
    setBegun(null);
    const cursor = begun.from + full.length + 1;
    requestAnimationFrame(() => {
      field.current?.focus();
      field.current?.setSelectionRange(cursor, cursor);
    });
  }

  function onKeyDown(event: KeyboardEvent) {
    // The keys belong to the input of Japanese and the like meanwhile.
    if (!isOpen || event.nativeEvent.isComposing) return;
    const user = users[chosen];
    const move = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (event.key === "Escape") {
      closed.current = begun.from;
      setBegun(null);
    } else if (move !== undefined) {
      setActive((chosen + move + users.length) % users.length);
    } else if (
      (event.key === "Enter" || event.key === "Tab") &&
      !event.shiftKey &&
      !event.ctrlKey &&
      !event.metaKey &&
      user &&
      // Whoever has written all of it wants the line to end.
      typed !== "" &&
      typed !== acct(user.username, user.host).toLowerCase()
    ) {
      write(user);
    } else return;
    event.preventDefault();
    // A dialog around the field would close.
    event.stopPropagation();
  }

  const at = begun?.from;
  // biome-ignore lint/correctness/useExhaustiveDependencies: its height goes with the users
  useLayoutEffect(() => {
    const { current } = list;
    const text = field.current;
    if (!isOpen || current === null || text === null || at === undefined) {
      return;
    }
    // Not every environment knows popovers; it stands in the page there.
    if (!current.matches(":popover-open")) current.showPopover?.();
    const place = () => putAt(current, caretOf(text, at));
    place();
    const view = window.visualViewport;
    view?.addEventListener("resize", place);
    view?.addEventListener("scroll", place);
    addEventListener("scroll", place, true);
    return () => {
      view?.removeEventListener("resize", place);
      view?.removeEventListener("scroll", place);
      removeEventListener("scroll", place, true);
    };
  }, [isOpen, at, users.length, field]);
  useEffect(() => {
    if (isOpen)
      list.current?.children[chosen]?.scrollIntoView?.({ block: "nearest" });
  }, [isOpen, chosen]);

  const shown: ReactNode = (
    <>
      <span className="visually-hidden" role="status">
        {isOpen &&
          `${users.length} ${users.length === 1 ? "suggestion" : "suggestions"}: arrow keys to choose, enter to write the name.`}
      </span>
      {isOpen && (
        <ul
          ref={list}
          id={id}
          className="suggestions"
          popover="manual"
          // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: a listbox is a list
          role="listbox"
          aria-label="Users"
        >
          {users.map((user, index) => (
            // biome-ignore lint/a11y/useKeyWithClickEvents: the field has the keys
            <li
              key={user.id}
              id={`${id}-${index}`}
              // biome-ignore lint/a11y/noNoninteractiveElementToInteractiveRole: as above
              role="option"
              tabIndex={-1}
              aria-selected={index === chosen && typed !== ""}
              // The focus stays in the field.
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => write(user)}
            >
              <Avatar url={user.avatarUrl} />
              <span className="names">
                <strong>
                  <PlainMfm
                    text={user.name || user.username}
                    emojis={user.emojis}
                  />
                </strong>
                <small>@{acct(user.username, user.host)}</small>
              </span>
            </li>
          ))}
        </ul>
      )}
    </>
  );

  return {
    list: shown,
    field: {
      "aria-autocomplete": "list" as const,
      ...(isOpen && {
        "aria-controls": id,
        ...(typed !== "" && { "aria-activedescendant": `${id}-${chosen}` }),
      }),
      onKeyDown,
      onSelect: (event: { nativeEvent: Event }) =>
        look(
          "isComposing" in event.nativeEvent && !!event.nativeEvent.isComposing,
        ),
      onCompositionStart: () => look(true),
      onCompositionEnd: () => look(),
      onBlur: () => setBegun(null),
    },
  };
}

/** From the edges of the screen, in pixels. */
const margin = 8;

/** Below the line, or above if there is more room, as with a keyboard. */
function putAt(
  list: HTMLElement,
  line: { left: number; top: number; bottom: number },
) {
  const view = window.visualViewport;
  const top = view?.offsetTop ?? 0;
  const bottom = top + (view?.height ?? innerHeight);
  list.style.maxHeight = "";
  const { width, height } = list.getBoundingClientRect();
  const below = bottom - line.bottom - margin;
  const above = line.top - top - margin;
  const isBelow = below >= height || below >= above;
  const room = Math.max(isBelow ? below : above, 0);
  const high = Math.min(height, room);
  const left = Math.min(line.left, innerWidth - width - margin);
  list.style.maxHeight = `${room}px`;
  list.style.left = `${Math.max(left, margin)}px`;
  list.style.top = `${isBelow ? line.bottom : line.top - high}px`;
}
