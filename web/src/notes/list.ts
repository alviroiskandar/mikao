import type { Note, NotePage } from "../pagedata.gen";

/**
 * A part of a list of notes, the newest first, that has no gaps. Its two
 * ends say where it continues. Notes enter it with withNewer and
 * withOlder only: they keep out duplicates and limit the length.
 */
export interface NoteList {
  notes: Note[];
  /** Asks for the notes after the last one; null if there are none. */
  older: string | null;
  /** Asks for those before the first one; null if none was known yet. */
  newer: string | null;
}

/**
 * How many notes a page holds. When one end grows beyond it, the other
 * loses as many, which can be loaded again.
 */
export const maxNotes = 200;

export const listOf = ({ items, next, newer }: NotePage): NoteList => ({
  notes: items,
  older: next,
  newer,
});

/**
 * Adds the notes that follow the one asked for, which list.newer was. If
 * the list has got another end since, they would leave a gap, and it stays
 * as it is.
 */
export function withNewer(
  list: NoteList,
  page: NotePage,
  asked: string,
): NoteList {
  if (list.newer !== asked) return list;
  const { fresh, notes } = merge(list, page);
  const all = [...fresh, ...notes];
  const kept = all.slice(0, maxNotes);
  // An empty list does not know what precedes the notes it gets.
  const older = list.notes.length === 0 ? page.next : list.older;
  return {
    notes: kept,
    older: kept.length < all.length ? (kept.at(-1)?.id ?? null) : older,
    newer: page.newer ?? list.newer,
  };
}

/** Adds the notes that precede the one asked for, which list.older was. */
export function withOlder(
  list: NoteList,
  page: NotePage,
  asked: string,
): NoteList {
  if (list.older !== asked) return list;
  const { fresh, notes } = merge(list, page);
  const all = [...notes, ...fresh];
  const kept = all.slice(-maxNotes);
  return {
    notes: kept,
    older: page.next,
    newer: kept.length < all.length ? (kept[0]?.id ?? null) : list.newer,
  };
}

/** Tells new notes from those the list has, of which the later counts. */
function merge(list: NoteList, page: NotePage) {
  const known = new Set(list.notes.map(({ id }) => id));
  const sent = new Map(page.items.map((note) => [note.id, note]));
  return {
    fresh: [...sent.values()].filter(({ id }) => !known.has(id)),
    notes: list.notes.map((note) => sent.get(note.id) ?? note),
  };
}
