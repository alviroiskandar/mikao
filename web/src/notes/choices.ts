import type { Emoji } from "../pagedata.gen";
import { unicodeEmojis } from "./unicode";

/** An emoji that one can choose. */
export interface Choice {
  /** An emoji, or ":name:" for a custom one. */
  text: string;
  /** Of a custom one, or empty. */
  url: string;
  /** Folders are parted by "/", as in Misskey. */
  category: string;
  /** In lower case, to find it by. */
  words: string;
}

export const common: Choice[] = unicodeEmojis.map(
  ({ emoji, words, category }) => ({ text: emoji, url: "", category, words }),
);

export const choiceOf = ({
  name,
  url,
  category = "",
  aliases = [],
}: Emoji): Choice => ({
  text: `:${name}:`,
  url,
  category,
  words: [name, ...aliases].join(" ").toLowerCase(),
});

/**
 * Writes an emoji as Misskey stores it: without the selector that makes a sign
 * colourful, unless it is part of a sequence.
 */
export const plainEmoji = (text: string) =>
  text.includes("\u200d") ? text : text.replaceAll("\ufe0f", "");

/** What to begin with, as long as nothing was used yet. */
const usual = ["👍", "❤️", "😆", "🤔", "😮", "🎉", "😢", "😡"];

/**
 * Returns the emoji that were used, the last one first, or some usual ones.
 * Custom ones that the server does not have any more are left out, and those
 * that cannot be used here.
 */
export function recentChoices(recent: string[], custom: Choice[]): Choice[] {
  const known = new Map(
    [...common, ...custom].map((choice) => [plainEmoji(choice.text), choice]),
  );
  return (recent.length > 0 ? recent : usual).flatMap((text) => {
    const choice = known.get(plainEmoji(text));
    if (choice) return [choice];
    // Any other emoji can be typed, or come from the reaction of somebody.
    return text.startsWith(":")
      ? []
      : [{ text, url: "", category: "", words: text }];
  });
}

/** Those with all words, first those whose name begins with the first. */
export function search(choices: Choice[], text: string): Choice[] {
  const words = text
    .toLowerCase()
    .split(/[\s:]+/)
    .filter(Boolean);
  const [first = ""] = words;
  const found = choices.filter((choice) =>
    words.every((word) => choice.words.includes(word)),
  );
  return [
    ...found.filter((choice) => choice.words.startsWith(first)),
    ...found.filter((choice) => !choice.words.startsWith(first)),
  ];
}

/** A category, or a part of its name that several have in common. */
export interface Folder {
  name: string;
  /** The names of all folders around it and its own, with "/" between. */
  path: string;
  folders: Folder[];
  choices: Choice[];
}

const unnamed = "Other";

/**
 * Sorts emoji into folders, in the order in which the categories come. The
 * name of the set tells folders of the same name in two sets apart.
 */
export function foldersOf(set: string, choices: Choice[]): Folder[] {
  const top: Folder = { name: set, path: set, folders: [], choices: [] };
  const known = new Map<string, Folder>();
  const byPath = new Map<string, Folder>();
  for (const choice of choices) {
    // Most follow one of the same category.
    let folder = known.get(choice.category);
    if (folder === undefined) {
      const names = choice.category
        .split("/")
        .map((name) => name.trim())
        .filter(Boolean)
        .slice(0, maxDepth);
      folder = top;
      for (const name of names.length > 0 ? names : [unnamed]) {
        const path: string = `${folder.path}/${name}`;
        let inside = byPath.get(path);
        if (inside === undefined) {
          inside = { name, path, folders: [], choices: [] };
          byPath.set(path, inside);
          folder.folders.push(inside);
        }
        folder = inside;
      }
      known.set(choice.category, folder);
    }
    folder.choices.push(choice);
  }
  return top.folders;
}

/** Deeper ones would leave no room for their names. */
const maxDepth = 5;

export const columns = 8;

/** A line of the picker. All are equally high. */
export type Row =
  | { kind: "title"; name: string }
  | { kind: "folder"; folder: Folder; depth: number; open: boolean }
  | { kind: "choices"; choices: Choice[] };

export function rowsOfChoices(choices: Choice[]): Row[] {
  const rows: Row[] = [];
  for (let i = 0; i < choices.length; i += columns) {
    rows.push({ kind: "choices", choices: choices.slice(i, i + columns) });
  }
  return rows;
}

/** What is in closed folders makes no rows. */
export const rowsOfFolders = (
  folders: Folder[],
  open: ReadonlySet<string>,
  depth = 0,
): Row[] =>
  folders.flatMap((folder): Row[] => {
    const isOpen = open.has(folder.path);
    const row: Row = { kind: "folder", folder, depth, open: isOpen };
    if (!isOpen) return [row];
    return [
      row,
      ...rowsOfFolders(folder.folders, open, depth + 1),
      ...rowsOfChoices(folder.choices),
    ];
  });
