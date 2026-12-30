import {
  type FocusEvent,
  type PointerEvent,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Avatar } from "../Avatar";
import { useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import { listenToAll } from "../happened";
import { Link } from "../Link";
import type { Account, Note, Reaction, UserReaction } from "../pagedata.gen";
import { useWords } from "../words";
import { useAccountPages } from "./account";
import { Name } from "./Note";
import { ReactionEmoji } from "./Reactions";
import "./whoReacted.css";

export const times = {
  /** How long the pointer rests on a reaction before mikao asks. */
  pause: 300,
  /** How long it may take from the reaction into the popup. */
  leave: 200,
  /** How long an answer counts. */
  kept: 30_000,
};
/** How many users show, as in Misskey. */
const maxShown = 10;
/** Of each, as in whoReacted.css. */
const rowHeight = 1.8;

interface Answer {
  users: UserReaction[];
  /** Whether the server has more of them. */
  more: boolean;
}
const answers = new Map<string, { at: number; answer: Promise<Answer> }>();

/**
 * How often the reaction of an account to a note was changed here. The number
 * of a reaction shows a change before the server knows of it, so what it said
 * meanwhile does not count.
 */
const rounds = new Map<string, number>();
const roundOf = (accountId: string | undefined, { id }: Note) =>
  rounds.get(`${accountId} /notes/${encodeURIComponent(id)}/reaction`) ?? 0;
listenToAll((happened) => {
  if (happened.what !== "changed") return;
  const { accountId, path } = happened;
  if (!path.endsWith("/reaction")) return;
  const key = `${accountId} ${path}`;
  rounds.set(key, (rounds.get(key) ?? 0) + 1);
});

async function read(account: Account, note: Note, reaction: string) {
  const query = `?reaction=${encodeURIComponent(reaction)}`;
  const { items, next } = await sendAs<{
    items: UserReaction[];
    next: string | null;
  }>(account, "GET", `/notes/${encodeURIComponent(note.id)}/reactions${query}`);
  return { users: items, more: next !== null };
}

/** An answer is for a number of reactions, and wrong once that is another. */
function ask(account: Account, note: Note, given: Reaction): Promise<Answer> {
  const { reaction, count, mine } = given;
  const round = roundOf(account.id, note);
  const key = JSON.stringify([
    account.id,
    note.id,
    reaction,
    count,
    mine,
    round,
  ]);
  const known = answers.get(key);
  if (known && Date.now() - known.at < times.kept) return known.answer;
  if (answers.size > 100) answers.clear();
  const answer = read(account, note, reaction);
  answers.set(key, { at: Date.now(), answer });
  answer.catch(() => answers.delete(key));
  return answer;
}

/**
 * Tells which reaction the pointer rests on, or the keyboard has reached. A
 * finger only touches: it goes to the page of all reactions.
 */
export function useResting() {
  const [resting, setResting] = useState<{
    reaction: string;
    at: HTMLElement;
  } | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const later = useCallback((change: () => void, time: number) => {
    clearTimeout(timer.current);
    timer.current = setTimeout(change, time);
  }, []);
  useEffect(() => () => clearTimeout(timer.current), []);
  const leave = useCallback(
    () => later(() => setResting(null), times.leave),
    [later],
  );
  const stay = useCallback(() => clearTimeout(timer.current), []);
  const close = useCallback(() => {
    clearTimeout(timer.current);
    setResting(null);
  }, []);
  const on = (reaction: string) => {
    const rest = (at: HTMLElement) =>
      later(() => setResting({ reaction, at }), times.pause);
    return {
      onPointerEnter: (event: PointerEvent<HTMLElement>) => {
        if (event.pointerType !== "touch") rest(event.currentTarget);
      },
      onPointerLeave: (event: PointerEvent<HTMLElement>) => {
        if (event.pointerType !== "touch") leave();
      },
      onFocus: (event: FocusEvent<HTMLElement>) => {
        // Not after a click or a touch.
        if (event.target.matches(":focus-visible")) rest(event.currentTarget);
      },
      onBlur: leave,
    };
  };
  return { resting, on, stay, leave, close };
}

interface Props {
  note: Note;
  given: Reaction;
  /** What the popup is beside. */
  at: HTMLElement;
  /** What a click on the reaction does, or empty. */
  hint: string;
  stay: () => void;
  leave: () => void;
  close: () => void;
}

/** Lies over the page beside a reaction and says who gave it. */
export function WhoReacted({
  note,
  given,
  at,
  hint,
  stay,
  leave,
  close,
}: Props) {
  const { current } = useAccounts();
  const pages = useAccountPages();
  const words = useWords();
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [problem, setProblem] = useState("");
  const [round, setRound] = useState(0);
  const box = useRef<HTMLElement>(null);
  const { reaction, url, count, mine } = given;

  useEffect(
    () => listenToAll(() => setRound(roundOf(current?.id, note))),
    [current?.id, note],
  );
  // biome-ignore lint/correctness/useExhaustiveDependencies: a number that has changed asks again
  useEffect(() => {
    if (current === null) return;
    let gone = false;
    ask(current, note, given).then(
      (found) => {
        if (gone) return;
        setAnswer(found);
        setProblem("");
      },
      (caught) => {
        if (gone) return;
        setProblem(
          caught instanceof ApiError ? caught.message : "That did not work.",
        );
      },
    );
    return () => {
      gone = true;
    };
  }, [current?.id, note.id, reaction, count, mine, round]);

  useLayoutEffect(() => {
    const { current } = box;
    if (current === null) return;
    // Not every environment knows popovers; it stands in the page there.
    current.showPopover?.();
    const place = () => putBeside(current, at);
    place();
    const size = new ResizeObserver(place);
    size.observe(current);
    addEventListener("scroll", place, true);
    addEventListener("resize", place);
    return () => {
      size.disconnect();
      removeEventListener("scroll", place, true);
      removeEventListener("resize", place);
    };
  }, [at]);

  useEffect(() => {
    const press = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      // A dialog around the note stays.
      event.preventDefault();
      event.stopPropagation();
      if (box.current?.contains(document.activeElement)) {
        at.querySelector("button")?.focus();
      }
      close();
    };
    document.addEventListener("keydown", press, true);
    return () => document.removeEventListener("keydown", press, true);
  }, [at, close]);

  const shown = answer?.users.slice(0, maxShown) ?? [];
  // The number counts users whom the server may not name. Only if it has another
  // part, that is the best that there is.
  const known = answer?.users.length ?? 0;
  const left = Math.max(answer?.more ? count : 0, known) - shown.length;
  // As many as there will be, so that nothing moves when they come.
  const rows = Math.min(count, maxShown);
  const name = /^:([^:@]+)(?:@([^:]*))?:$/.exec(reaction);
  const host = name?.[2] && name[2] !== "." ? name[2] : "";
  return (
    <section
      ref={box}
      className="who-reacted"
      aria-label={words.Reactions}
      popover="manual"
      onPointerEnter={stay}
      onPointerLeave={leave}
      // The keyboard gets from the reaction to the links.
      onFocus={stay}
      onBlur={leave}
    >
      <div className="who-with">
        <ReactionEmoji reaction={reaction} url={url} />
        {name && (
          <span className="who-name">
            :{name[1]}:{host && <small>{host}</small>}
          </span>
        )}
      </div>
      <div className="who-users">
        {problem ? (
          <p className="muted">{problem}</p>
        ) : (
          <ul
            aria-busy={answer === null}
            style={{ flexBasis: `${rows * rowHeight}rem` }}
          >
            {shown.map(({ id, user }) => (
              <li key={id}>
                <Avatar url={user.avatarUrl} />
                <Name user={user} />
              </li>
            ))}
            {answer === null &&
              Array.from({ length: rows }, (_, index) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: they are all the same
                <li key={index} className="who-awaited">
                  <span className="account-avatar" />
                </li>
              ))}
            {answer !== null && shown.length === 0 && (
              <li className="muted">The server does not say who.</li>
            )}
          </ul>
        )}
        <p className="who-all">
          {left > 0 ? (
            <Link href={pages.reactions(note.id, reaction)}>
              and {left} more
            </Link>
          ) : (
            <Link href={pages.reactions(note.id)}>
              All {words.Reactions.toLowerCase()}
            </Link>
          )}
          {hint && <small>{hint}</small>}
        </p>
      </div>
    </section>
  );
}

/** From the edges of the screen and from the reaction, in pixels. */
const margin = 8;
const gap = 6;

/**
 * Above the reaction, or below it if there is more room. It never lies over the
 * reaction, which one may be about to click: then the names scroll.
 */
function putBeside(box: HTMLElement, at: HTMLElement) {
  const { left, top, bottom } = at.getBoundingClientRect();
  // All of it, whatever it was limited to before.
  box.style.maxHeight = "";
  const { width, height } = box.getBoundingClientRect();
  const above = top - gap - margin;
  const below = innerHeight - bottom - gap - margin;
  const isAbove = above >= height || above >= below;
  const room = Math.max(isAbove ? above : below, 0);
  const high = Math.min(height, room);
  const most = innerWidth - width - margin;
  box.style.maxHeight = `${room}px`;
  box.style.left = `${Math.max(Math.min(left, most), margin)}px`;
  box.style.top = `${isAbove ? top - gap - high : bottom + gap}px`;
}
