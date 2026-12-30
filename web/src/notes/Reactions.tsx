import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { Problem, useReady } from "../Form";
import type { Note, Reaction } from "../pagedata.gen";
import { useWords } from "../words";
import { CustomEmoji } from "./Emoji";
import { sameAs, useReacting } from "./reacting";
import { useResting, WhoReacted } from "./WhoReacted";
import { mineOf, useNoteWrites } from "./writes";

/** A note can have thousands of different ones. */
const maxShown = 30;

interface Props {
  note: Note;
  /** Whether a click on a reaction adds the same one, or removes one's own. */
  usable: boolean;
}

export function Reactions({ note, usable }: Props) {
  const [all, setAll] = useState(false);
  const words = useWords();
  const ready = useReady();
  const possible = useNoteWrites(note);
  const writes = usable && !note.hidden ? possible : null;
  const { react, busy, error, said } = useReacting(note, writes);
  const refocus = useFocusAfterRemoval();
  const reactions = useStableOrder(note.reactions);
  const mine = mineOf(note);
  const { resting, on, ...popup } = useResting();

  /** Says what a click on a reaction does, or nothing if it does nothing. */
  function hintOf(given: Reaction): string {
    const to = writes && sameAs(given, mine);
    if (writes !== null && given.mine) return `Remove your ${words.reaction}`;
    if (!to) return "";
    if (!words.reactionsDiffer) return words.Like;
    return `React with ${to.text}${given.ownUrl ? " of your server" : ""}`;
  }
  const rested = reactions.find(
    ({ reaction }) => reaction === resting?.reaction,
  );
  const { close } = popup;
  // Without a word of the pointer, as after a click that removes the last one.
  useEffect(() => {
    if (resting && !(rested && resting.at.isConnected)) close();
  });

  const shown = all
    ? reactions
    : reactions.filter(({ mine }, index) => mine || index < maxShown);
  const rest = reactions.length - shown.length;
  return (
    <>
      {reactions.length > 0 && (
        <ul className="reactions" aria-label={words.Reactions}>
          {shown.map((given) => {
            const { reaction, count } = given;
            const to = writes && sameAs(given, mine);
            const what = (
              <>
                <ReactionEmoji {...given} titled={false} /> {count}
              </>
            );
            if (writes === null || (to === null && !given.mine)) {
              return (
                <li
                  key={reaction}
                  className={given.mine ? "mine" : undefined}
                  {...on(reaction)}
                >
                  {what}
                  {given.mine && (
                    <span className="visually-hidden"> (one is yours)</span>
                  )}
                </li>
              );
            }
            return (
              <li key={reaction} {...on(reaction)}>
                <button
                  type="button"
                  disabled={!ready}
                  aria-pressed={given.mine}
                  aria-busy={busy}
                  aria-description={hintOf(given)}
                  onClick={(event) => {
                    refocus(event.currentTarget);
                    react(given.mine ? null : to);
                  }}
                >
                  {what}
                </button>
              </li>
            );
          })}
          {rest > 0 && (
            <li className="more">
              <button type="button" onClick={() => setAll(true)}>
                {rest} more
              </button>
            </li>
          )}
        </ul>
      )}
      {resting && rested && !note.hidden && (
        <WhoReacted
          key={rested.reaction}
          note={note}
          given={rested}
          at={resting.at}
          hint={hintOf(rested)}
          {...popup}
        />
      )}
      {error && <Problem text={error} />}
      {said && <p role="status">{said}</p>}
    </>
  );
}

/**
 * Keeps reactions where they are while their numbers change, so that no other
 * one moves below the finger. New ones come last.
 */
function useStableOrder(reactions: Reaction[]): Reaction[] {
  const order = useRef<string[]>([]);
  const byName = new Map(reactions.map((given) => [given.reaction, given]));
  const names = new Set([...order.current, ...byName.keys()]);
  const sorted = [...names].flatMap((name) => byName.get(name) ?? []);
  useLayoutEffect(() => {
    order.current = sorted.map(({ reaction }) => reaction);
  });
  return sorted;
}

/**
 * The last reaction of its kind goes with the button that removed it. The
 * focus moves on to the buttons of the note then.
 */
function useFocusAfterRemoval() {
  const clicked = useRef<{ button: Element; note: Element | null }>(null);
  useLayoutEffect(() => {
    if (clicked.current === null) return;
    const { button, note } = clicked.current;
    if (button.isConnected) return;
    clicked.current = null;
    if (document.activeElement !== document.body) return;
    note?.querySelector<HTMLElement>(".note-actions button")?.focus();
  });
  return (button: Element) => {
    clicked.current = { button, note: button.closest("article") };
  };
}

/** An emoji as Misskey names it in reactions: "👍" or ":name@host:". */
export function ReactionEmoji({
  reaction,
  url,
  titled,
}: Pick<Reaction, "reaction" | "url"> & { titled?: boolean }) {
  const name = /^:([^:@]+)(@[^:]*)?:$/.exec(reaction)?.[1];
  return (
    <span className="reaction">
      {name === undefined ? (
        <span className="emoji-sign">{reaction}</span>
      ) : (
        <CustomEmoji name={name} url={url} titled={titled} />
      )}
    </span>
  );
}
