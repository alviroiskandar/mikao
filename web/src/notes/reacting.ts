import { useRef, useState } from "react";

import { useAction } from "../Form";
import type { Note, Reaction } from "../pagedata.gen";
import { plainEmoji } from "./choices";
import { noticeUsed } from "./recent";
import { mineOf, type NoteWrites } from "./writes";

/** What Misskey stores for a like. */
export const heart = "\u2764";

/** What to react with: an emoji or ":name:", and the URL of a custom one. */
export interface Wanted {
  text: string;
  url: string;
}

/**
 * The notes whose reaction is on its way to the server. What fails is undone,
 * so a second change has to wait for the first, wherever it was made.
 */
const running = new Set<string>();

/** Changes the reaction of the account to a note, and says how that went. */
export function useReacting(note: Note, writes: NoteWrites | null) {
  const wanted = useRef<Wanted | null>(null);
  const [said, setSaid] = useState("");
  const key = `${writes?.account.id} ${note.id}`;
  const { run, busy, error } = useAction(async () => {
    if (writes === null) return;
    const { current: to } = wanted;
    running.add(key);
    try {
      if (to === null) {
        await writes.unreact();
        return;
      }
      const now = mineOf(await writes.react(to.text, to.url));
      if (note.accepts !== "likes") noticeUsed(writes.account, to.text);
      if (plainEmoji(to.text) !== heart && now?.reaction === heart) {
        setSaid("The server took a heart instead.");
      }
    } finally {
      running.delete(key);
    }
  });
  return {
    /** Replaces the reaction there may be, or removes it. */
    react(to: Wanted | null) {
      if (running.has(key)) return;
      wanted.current = to;
      setSaid("");
      void run();
    },
    busy,
    error,
    said,
  };
}

/**
 * Returns what the account sends to react like others did, or null if it
 * cannot. For a custom emoji of another server, that is the one of the same
 * name of its own.
 */
export function sameAs(
  { reaction, url, usable, ownUrl }: Reaction,
  mine: Reaction | undefined,
): Wanted | null {
  if (!usable) return null;
  const name = /^:([^:@]+)@/.exec(reaction)?.[1];
  if (name === undefined) return { text: reaction, url: "" };
  // It is there already, beside that of the other server.
  if (ownUrl && mine?.reaction === `:${name}@.:`) return null;
  return { text: `:${name}:`, url: ownUrl ?? url };
}
