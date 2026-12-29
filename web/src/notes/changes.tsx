import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useMemo,
  useSyncExternalStore,
} from "react";

import { useAccounts } from "../accounts";
import { useStream } from "../live/context";
import type { Note, NoteRef } from "../pagedata.gen";
import { useStill } from "../useStill";
import { type Changes, isNewer, NoteMemoryContext } from "./memory";

const none: Changes = new Map();

const ChangesContext = createContext<{
  changes: Changes;
  report: (id: string, note: Note | null) => void;
}>({ changes: none, report: () => {} });

/**
 * Returns a function that tells of a change of a note that the reader has
 * made: how it is now, or null if it was deleted. It shows wherever the note
 * does, also inside others and on other pages of the account.
 */
export const useReportNote = () => useContext(ChangesContext).report;

/** Returns a note as it is now, or null if it was deleted. */
export const useChanged = (note: Note) =>
  changed(note, useContext(ChangesContext).changes);

/** Gives the notes inside it the changes that their account has seen. */
export function NoteChanges({ children }: { children: ReactNode }) {
  const { current } = useAccounts();
  const notes = useContext(NoteMemoryContext).of(current?.id ?? "");
  const changes = useSyncExternalStore(notes.subscribe, notes.all, () => none);
  const stream = useStream();
  const holdStill = useStill();
  useEffect(
    () =>
      stream.listen(({ type, noteId, note }) => {
        if (type !== "changed" || noteId === null) return;
        if (!notes.isNews(noteId, note)) return;
        holdStill();
        notes.hear(noteId, note);
      }),
    [stream, notes, holdStill],
  );
  const value = useMemo(
    () => ({
      changes,
      report: (id: string, note: Note | null) => notes.report(id, note),
    }),
    [changes, notes],
  );
  return <ChangesContext value={value}>{children}</ChangesContext>;
}

/** Has the page told of changes of a note, and of those it shows inside. */
export function useWatched(note: Note) {
  const stream = useStream();
  const ids = shownIn(note).join();
  useEffect(() => stream.watch(ids.split(",")), [stream, ids]);
}

/** The ids of a note and of those inside it. */
const shownIn = (note: Note): string[] => [
  note.id,
  ...[note.reply?.note, note.renote?.note].flatMap((inside) =>
    inside ? shownIn(inside) : [],
  ),
];

export function changed(note: Note, changes: Changes): Note | null {
  if (changes.size === 0) return note;
  const change = changes.get(note.id);
  if (change?.note === null) return null;
  const now = change && isNewer(change, note) ? change.note : null;
  // What a note refers to stays, and is loaded less deep inside another.
  return {
    ...(now ? inPlaceOf(note, now) : note),
    reply: changedRef(note.reply, changes),
    renote: changedRef(note.renote, changes),
  };
}

/**
 * What the filters of an account on a Mastodon server do with a post depends on
 * where it shows, which nobody knows who has read it again.
 */
function inPlaceOf(note: Note, now: Note): Note {
  if (note.content === undefined) return now;
  const isEdited = (note.editedAt ?? null) !== (now.editedAt ?? null);
  const { filtered: _, ...rest } = now;
  return {
    ...rest,
    ...(note.filtered && { filtered: note.filtered }),
    files: isEdited ? now.files : note.files,
  };
}

function changedRef(ref: NoteRef | null, changes: Changes): NoteRef | null {
  if (ref === null) return null;
  const note = ref.note && changed(ref.note, changes);
  const deleted = ref.deleted || changes.get(ref.id)?.note === null;
  return { id: ref.id, deleted, note };
}
