import { createContext, type ReactNode, useContext } from "react";

import { useKept } from "../kept";
import type { Note, NoteRef, Page } from "../pagedata.gen";

/** Notes that have changed since the page got them; null if deleted. */
type Changes = ReadonlyMap<string, Note | null>;

const none: Changes = new Map();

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
  const report = (id: string, note: Note | null) =>
    setKept((last) => ({
      page,
      changes: new Map(last.page === page ? last.changes : none).set(id, note),
    }));
  return (
    <ChangesContext value={{ changes, report }}>{children}</ChangesContext>
  );
}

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
