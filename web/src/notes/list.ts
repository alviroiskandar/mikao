import { isAfter } from "../ids";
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
  /** Whether it had newer ones and has lost them. */
  cut: boolean;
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
  cut: false,
});

/**
 * Adds the notes that follow the one asked for, which list.newer was. If
 * the list has got another end since, they would leave a gap, and it stays
 * as it is.
 */
export function withNewer(
  list: NoteList,
  page: NotePage,
  asked: string | null,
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
    // Nothing follows if the answer is empty.
    cut: list.cut && page.items.length > 0,
  };
}

/**
 * Adds notes that have just arrived to a list that has all before them. One
 * from another server can be older than those that are there, and takes its
 * place among them. Returns null if there is no room: that is so if a note
 * would have to go that isNeeded, or if the list has lost its newest and has
 * not caughtUp since.
 */
export function withArrived(
  list: NoteList,
  arrived: Note[],
  isNeeded: (id: string) => boolean,
  caughtUp = false,
): NoteList | null {
  if (list.cut && !caughtUp) return null;
  const last = list.notes.at(-1);
  // What is older than the list is in the part that follows.
  const fitting = arrived.filter(
    ({ id }) =>
      last === undefined || list.older === null || isAfter(id, last.id),
  );
  const { fresh, notes } = merge(list, { items: fitting });
  if (fresh.length === 0) return { ...list, notes, cut: false };
  const all = [...fresh, ...notes].sort((a, b) =>
    a.id === b.id ? 0 : isAfter(a.id, b.id) ? -1 : 1,
  );
  const kept = all.slice(0, maxNotes);
  if (all.slice(maxNotes).some(({ id }) => isNeeded(id))) return null;
  const newest = kept[0]?.id ?? null;
  return {
    notes: kept,
    older: kept.length < all.length ? (kept.at(-1)?.id ?? null) : list.older,
    newer:
      list.newer !== null && newest !== null && isAfter(list.newer, newest)
        ? list.newer
        : newest,
    cut: false,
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
    cut: list.cut || kept.length < all.length,
  };
}

interface Renewing {
  /** Whether a note that is newer than all of the answer stays in the list. */
  keepsNewer: boolean;
  /** Whether the reader is doing something with a note, which then stays. */
  isInUse: (id: string) => boolean;
  /** Whether a note may not go for lack of room. */
  isNeeded: (id: string) => boolean;
}

/**
 * Puts what the server has now in the place of a part of the list: of what
 * follows the note "after", or of its beginning. Notes that the server has no
 * longer in that part go. old has the ids of those that come after it, of
 * which nothing new is known. Returns null if notes would be missing between
 * the answer and the rest of the list.
 */
export function withAnswer(
  list: NoteList,
  page: NotePage,
  after: string | null,
  { keepsNewer, isInUse, isNeeded }: Renewing,
): { list: NoteList; old: string[] } | null {
  const begin =
    after === null ? 0 : list.notes.findIndex(({ id }) => id === after) + 1;
  if (after !== null && begin === 0) return null;
  const [first, last] = [page.items[0], page.items.at(-1)];
  if (last === undefined && page.next !== null) return null;
  const isPast = (id: string) =>
    page.next !== null && last !== undefined && isAfter(last.id, id);
  const isAbove = (id: string) => first === undefined || isAfter(id, first.id);

  const rest = list.notes.slice(begin);
  const past = rest.filter(({ id }) => isPast(id));
  if (page.next !== null && rest.length > 0 && past.length === rest.length) {
    return null;
  }
  const sent = new Set(page.items.map(({ id }) => id));
  const staying = rest.filter(
    ({ id }) =>
      !isPast(id) &&
      !sent.has(id) &&
      ((keepsNewer && isAbove(id)) || isInUse(id)),
  );
  const renewed = [...page.items, ...staying].sort((a, b) =>
    isAfter(b.id, a.id) ? 1 : isAfter(a.id, b.id) ? -1 : 0,
  );
  const all = [...list.notes.slice(0, begin), ...renewed, ...past];
  const needed = all.findLastIndex(({ id }) => isNeeded(id)) + 1;
  const notes = all.slice(0, Math.max(maxNotes, needed));
  const keepsEnd =
    after !== null || (keepsNewer && staying.some(({ id }) => isAbove(id)));
  return {
    list: {
      notes,
      older:
        notes.length < all.length
          ? (notes.at(-1)?.id ?? null)
          : past.length > 0
            ? list.older
            : page.next,
      newer: keepsEnd ? list.newer : (page.newer ?? list.newer),
      cut: keepsEnd && list.cut,
    },
    old: past.map(({ id }) => id),
  };
}

/** Tells new notes from those the list has, of which the later counts. */
function merge(list: NoteList, page: Pick<NotePage, "items">) {
  const known = new Set(list.notes.map(({ id }) => id));
  const sent = new Map(page.items.map((note) => [note.id, note]));
  return {
    fresh: [...sent.values()].filter(({ id }) => !known.has(id)),
    notes: list.notes.map((note) => sent.get(note.id) ?? note),
  };
}
