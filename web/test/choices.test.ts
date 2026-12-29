import { expect, test } from "vitest";

import {
  type Choice,
  common,
  foldersOf,
  type Row,
  recentChoices,
  rowsOfFolders,
  search,
} from "../src/notes/choices";

const emoji = (name: string, category = "", words = name): Choice => ({
  text: `:${name}:`,
  url: `https://m.example/${name}.png`,
  category,
  words,
});

/** Writes rows as lines, with one mark for each level. */
const written = (rows: Row[]) =>
  rows.map((row) =>
    row.kind === "folder"
      ? `${"-".repeat(row.depth)}${row.folder.name} ${row.folder.folders.length}/${row.folder.choices.length}`
      : row.kind === "choices"
        ? row.choices.map(({ text }) => text).join(" ")
        : row.name,
  );

const some = [
  emoji("a", "animals/cats"),
  emoji("b", "animals / dogs"),
  emoji("c", "animals"),
  emoji("d"),
  emoji("e", " / "),
  emoji("f", "animals/cats"),
];

test("categories are folders, and closed ones have no rows", () => {
  const folders = foldersOf("custom", some);
  expect(written(rowsOfFolders(folders, new Set()))).toEqual([
    "animals 2/1",
    "Other 0/2",
  ]);
  const open = new Set(["custom/animals", "custom/animals/cats"]);
  expect(written(rowsOfFolders(folders, open))).toEqual([
    "animals 2/1",
    "-cats 0/2",
    ":a: :f:",
    "-dogs 0/1",
    ":c:",
    "Other 0/2",
  ]);
});

test("many categories and deep ones", () => {
  const many = Array.from({ length: 15_000 }, (_, i) =>
    emoji(`e${i}`, `c${i}`),
  );
  expect(foldersOf("custom", many)).toHaveLength(15_000);
  const [folder] = foldersOf("custom", [emoji("a", "x/".repeat(500))]);
  let depth = 1;
  for (let at = folder?.folders[0]; at; at = at.folders[0]) depth++;
  expect(depth).toBe(5);
});

test("recent emoji without those that are gone", () => {
  const texts = (recent: string[]) =>
    recentChoices(recent, some).map(({ text }) => text);
  expect(texts([":b:", ":gone:", "👍", "🪿"])).toEqual([":b:", "👍", "🪿"]);
  // Without any, there are some to begin with.
  const known = new Set(common.map(({ text }) => text));
  expect(texts([]).length).toBeGreaterThan(5);
  expect(texts([]).every((text) => known.has(text))).toBe(true);
});

test("a search shows first what begins with it", () => {
  const cats = [emoji("blobcat"), emoji("cat"), emoji("dog", "", "dog cat")];
  const found = (text: string) => search(cats, text).map(({ text }) => text);
  expect(found("cat")).toEqual([":cat:", ":blobcat:", ":dog:"]);
  expect(found(":CAT: dog")).toEqual([":dog:"]);
  expect(found("bird")).toEqual([]);
});
