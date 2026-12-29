import type {
  Account,
  Column,
  ColumnKind,
  ColumnLayout,
  ColumnPlace,
} from "../pagedata.gen";

// How columns are arranged, and every way to change that. A change returns
// the same layout if there is nothing to do, so that a button for it can be
// left out. mikao checks the limits, too: internal/service/columns.go.

export const limits = {
  columns: 20,
  /** Of a place, in pixels. columns.css has a class for each step. */
  width: { min: 280, max: 800, step: 20 },
  /** What the shares of a place add up to: its height in equal parts. */
  parts: 12,
  /** How many columns stand one below the other. It divides the parts. */
  stack: 4,
};

const usualWidth = 340;

/** Makes the same change to any layout that is there by then. */
export type Change = (layout: ColumnLayout) => ColumnLayout;

/** Where a column goes in relation to another one. */
export type Side = "left" | "right" | "above" | "below";

export const columnsOf = ({ places }: ColumnLayout): Column[] =>
  places.flatMap(({ columns }) => columns);

const withPlaces = (
  layout: ColumnLayout,
  places: ColumnPlace[],
): ColumnLayout => ({ ...layout, places });

/** Gives all columns of a place the same height. */
const even = (columns: Column[]): Column[] =>
  columns.map((column) => ({
    ...column,
    share: Math.max(Math.floor(limits.parts / columns.length), 1),
  }));

function find({ places }: ColumnLayout, id: string) {
  for (const [at, place] of places.entries()) {
    const row = place.columns.findIndex((column) => column.id === id);
    const column = place.columns[row];
    if (column) return { at, row, place, column };
  }
  return null;
}

/** An id that no column of the layout has. */
export function newId(layout: ColumnLayout): string {
  const taken = new Set(columnsOf(layout).map(({ id }) => id));
  for (;;) {
    const id = Math.random().toString(36).slice(2, 10);
    if (id !== "" && !taken.has(id)) return id;
  }
}

/** Adds a column in a place of its own, right of another one or at the end. */
export const add =
  (column: Omit<Column, "share">, after?: string): Change =>
  (layout) => {
    if (columnsOf(layout).length >= limits.columns) return layout;
    if (find(layout, column.id)) return layout;
    const beside = after === undefined ? null : find(layout, after);
    const at = beside ? beside.at + 1 : layout.places.length;
    return withPlaces(
      layout,
      layout.places.toSpliced(at, 0, {
        width: usualWidth,
        columns: even([{ ...column, share: 1 }]),
      }),
    );
  };

export const remove =
  (id: string): Change =>
  (layout) => {
    const found = find(layout, id);
    if (found === null) return layout;
    const left = found.place.columns.filter((column) => column.id !== id);
    return withPlaces(
      layout,
      left.length === 0
        ? layout.places.toSpliced(found.at, 1)
        : layout.places.with(found.at, { ...found.place, columns: even(left) }),
    );
  };

/** Puts a column beside another one, or above or below it in its place. */
export const put =
  (id: string, side: Side, other: string): Change =>
  (layout) => {
    const from = find(layout, id);
    const before = find(layout, other);
    if (from === null || before === null || id === other) return layout;
    const isStacked = side === "above" || side === "below";
    if (isStacked && from.at === before.at) {
      // Within a place, heights stay with their columns.
      const others = from.place.columns.filter((column) => column.id !== id);
      const row = others.findIndex((column) => column.id === other);
      const columns = others.toSpliced(
        side === "above" ? row : row + 1,
        0,
        from.column,
      );
      if (columns.every((column, i) => column === from.place.columns[i])) {
        return layout;
      }
      return withPlaces(
        layout,
        layout.places.with(from.at, { ...from.place, columns }),
      );
    }
    if (isStacked && before.place.columns.length >= limits.stack) return layout;
    const without = remove(id)(layout);
    const to = find(without, other);
    if (to === null) return layout;
    if (isStacked) {
      const columns = to.place.columns.toSpliced(
        side === "above" ? to.row : to.row + 1,
        0,
        from.column,
      );
      return withPlaces(
        without,
        without.places.with(to.at, { ...to.place, columns: even(columns) }),
      );
    }
    const at = side === "left" ? to.at : to.at + 1;
    // It is there already.
    if (from.place.columns.length === 1 && at === from.at) return layout;
    return withPlaces(
      without,
      without.places.toSpliced(at, 0, {
        width: from.place.width,
        columns: even([from.column]),
      }),
    );
  };

/**
 * Moves a column by one: out of its stack if it is in one, or else past the
 * next place; or within its stack.
 */
export const move =
  (id: string, to: "left" | "right" | "up" | "down"): Change =>
  (layout) => {
    const found = find(layout, id);
    if (found === null) return layout;
    const { at, row, place } = found;
    const by = to === "left" || to === "up" ? -1 : 1;
    if (to === "up" || to === "down") {
      const other = place.columns[row + by];
      return other
        ? put(id, to === "up" ? "above" : "below", other.id)(layout)
        : layout;
    }
    const other =
      place.columns.length > 1
        ? place.columns.find((column) => column.id !== id)
        : layout.places[at + by]?.columns[0];
    return other ? put(id, to, other.id)(layout) : layout;
  };

/** Puts a column below those of the place at its left. */
export const stackLeft =
  (id: string): Change =>
  (layout) => {
    const found = find(layout, id);
    const last = found && layout.places[found.at - 1]?.columns.at(-1);
    return last ? put(id, "below", last.id)(layout) : layout;
  };

export const fitWidth = (pixels: number): number => {
  const { min, max, step } = limits.width;
  return Math.min(Math.max(Math.round(pixels / step) * step, min), max);
};

/** Gives the place of a column another width. */
export const resize =
  (id: string, pixels: number): Change =>
  (layout) => {
    const found = find(layout, id);
    const width = fitWidth(pixels);
    if (found === null || found.place.width === width) return layout;
    return withPlaces(
      layout,
      layout.places.with(found.at, { ...found.place, width }),
    );
  };

/** Gives a column another share, at the cost of the one below it. */
export const setShare =
  (id: string, share: number): Change =>
  (layout) => {
    const found = find(layout, id);
    const below = found?.place.columns[found.row + 1];
    if (!found || !below) return layout;
    const both = found.column.share + below.share;
    const now = Math.min(Math.max(Math.round(share), 1), both - 1);
    if (now === found.column.share || both < 2) return layout;
    const columns = found.place.columns
      .with(found.row, { ...found.column, share: now })
      .with(found.row + 1, { ...below, share: both - now });
    return withPlaces(
      layout,
      layout.places.with(found.at, { ...found.place, columns }),
    );
  };

/** Says how mikao writes the user whose profile a column shows. */
export const setUser =
  (id: string, user: string): Change =>
  (layout) => {
    const found = find(layout, id);
    if (found === null || found.column.user === user) return layout;
    const columns = found.place.columns.with(found.row, {
      ...found.column,
      user,
    });
    return withPlaces(
      layout,
      layout.places.with(found.at, { ...found.place, columns }),
    );
  };

/** Says whether the columns of an account get what is new by themselves. */
export const setQuiet =
  (connection: string, isQuiet: boolean): Change =>
  (layout) => {
    if (layout.quiet.includes(connection) === isQuiet) return layout;
    return {
      ...layout,
      quiet: isQuiet
        ? [...layout.quiet, connection]
        : layout.quiet.filter((id) => id !== connection),
    };
  };

/** The path of the page that a column shows, below that of the account. */
export const pathOfColumn = ({ kind, user }: Pick<Column, "kind" | "user">) =>
  kind === "user" ? `/users/${user}` : `/${kind}`;

/** Which column would show a page, if one can. */
export function columnFor(path: string): Pick<Column, "kind" | "user"> | null {
  const name = path.replace(/[?#].*/, "").slice(1);
  const user = /^users\/([^/]+)$/.exec(name)?.[1];
  if (user !== undefined) {
    return { kind: "user", user: decodeURIComponent(user) };
  }
  const kinds: ColumnKind[] = [
    "home",
    "local",
    "social",
    "global",
    "notifications",
    "scheduled",
  ];
  const kind = kinds.find((kind) => kind === name);
  return kind ? { kind, user: "" } : null;
}

/** The kinds that mikao can show of an account. */
export const kindsFor = ({ can }: Pick<Account, "can">): ColumnKind[] => [
  ...can.timelines,
  ...(can.notifications ? (["notifications"] as const) : []),
  ...(can.write ? (["scheduled"] as const) : []),
  "user",
];

/** Writes the name of a user like mikao does, or returns null if it is none. */
export function userNamed(text: string, ownHost: string): string | null {
  const [, name, host] =
    /^@?(\w(?:[\w.-]*\w)?)(?:@([^@/\s]+))?$/.exec(text.trim()) ?? [];
  if (name === undefined) return null;
  if (host === undefined) return name;
  const written = URL.parse(`https://${host}`)?.host;
  if (!written) return null;
  return written === ownHost ? name : `${name}@${written}`;
}
