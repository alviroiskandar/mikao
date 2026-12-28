import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useRef,
} from "react";

import { useKept } from "../kept";
import { useStream } from "../live/context";
import type { Note, NoteRef, Page } from "../pagedata.gen";
import { useStill } from "../useStill";

/** Notes that have changed since the page got them; null if deleted. */
type Changes = ReadonlyMap<string, Note | null>;

const none: Changes = new Map();

/**
 * How long after the reader has changed a note what the stream says of it is
 * ignored: it may have been read before. The server tells of their own
 * change as well, and mikao reads the note again no sooner than 2.5 seconds
 * after that.
 */
const ownChange = 2_000;

const ChangesContext = createContext<{
  changes: Changes;
  report: (id: string, note: Note | null) => void;
}>({ changes: none, report: () => {} });

/**
 * Returns a function that tells the page of a change of a note: how it is
 * now, or null if it was deleted. It shows wherever the note does, also
 * inside others, and also after going back to the page.
 */
export const useReportNote = () => useContext(ChangesContext).report;

/** Returns a note as it is now, or null if it was deleted. */
export const useChanged = (note: Note) =>
  changed(note, useContext(ChangesContext).changes);

interface ProviderProps {
  /** Loading it again brings notes that have the changes. */
  page: Page;
  children: ReactNode;
}

export function NoteChanges({ page, children }: ProviderProps) {
  const [kept, setKept] = useKept("changes of notes", { page, changes: none });
  const changes = kept.page === page ? kept.changes : none;
  const change = (id: string, note: Note | null) =>
    setKept((last) => ({
      page,
      changes: new Map(last.page === page ? last.changes : none).set(id, note),
    }));
  const reported = useRef(new Map<string, number>());
  const report = (id: string, note: Note | null) => {
    reported.current.set(id, performance.now());
    change(id, note);
  };

  const stream = useStream();
  const holdStill = useStill();
  const changeNow = useRef(change);
  useEffect(() => {
    changeNow.current = change;
  });
  useEffect(
    () =>
      stream.listen(({ type, noteId, note }) => {
        if (type !== "changed" || noteId === null) return;
        const own = reported.current.get(noteId);
        if (
          note !== null &&
          own !== undefined &&
          performance.now() - own < ownChange
        ) {
          return;
        }
        holdStill();
        changeNow.current(noteId, note);
      }),
    [stream, holdStill],
  );
  return (
    <ChangesContext value={{ changes, report }}>{children}</ChangesContext>
  );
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
  const now = changes.get(note.id);
  if (now === null) return null;
  // What a note refers to stays, and is loaded less deep inside another.
  return {
    ...(now ?? note),
    reply: changedRef(note.reply, changes),
    renote: changedRef(note.renote, changes),
  };
}

function changedRef(ref: NoteRef | null, changes: Changes): NoteRef | null {
  if (ref === null) return null;
  const note = ref.note && changed(ref.note, changes);
  const deleted = ref.deleted || changes.get(ref.id) === null;
  return { id: ref.id, deleted, note };
}
