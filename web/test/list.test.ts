import { expect, test } from "vitest";

import { noteWith } from "../samples/notes";
import {
  listOf,
  maxNotes,
  type NoteList,
  withNewer,
  withOlder,
} from "../src/notes/list";
import type { NotePage } from "../src/pagedata.gen";

const pageOf = (
  ids: number[],
  next: string | null,
  newer: string | null,
): NotePage => ({
  items: ids.map((id) => noteWith({ id: String(id) })),
  next,
  newer,
});
const range = (from: number, to: number) =>
  Array.from({ length: from - to + 1 }, (_, i) => from - i);
const ids = ({ notes }: NoteList) => notes.map(({ id }) => Number(id));

test("a list grows at both ends", () => {
  let list = listOf(pageOf([6, 5], "5", "6"));
  list = withNewer(list, pageOf([8, 7], "7", "8"), "6");
  list = withOlder(list, pageOf([4, 3], "3", "4"), "5");
  expect(ids(list)).toEqual([8, 7, 6, 5, 4, 3]);
  expect(list).toMatchObject({ older: "3", newer: "8" });
  list = withOlder(list, pageOf([], null, null), "3");
  list = withNewer(list, pageOf([], null, "8"), "8");
  expect(ids(list)).toHaveLength(6);
  expect(list).toMatchObject({ older: null, newer: "8" });
});

test("a note is there once, as it was sent last", () => {
  const list = listOf(pageOf([6, 5], "5", "6"));
  const page = pageOf([7, 6, 7], "6", "7");
  page.items[1] = noteWith({ id: "6", text: "edited" });
  const longer = withNewer(list, page, "6");
  expect(ids(longer)).toEqual([7, 6, 5]);
  expect(longer.notes[1]?.text).toBe("edited");
});

test("what comes after another end is not added", () => {
  const list = listOf(pageOf([6, 5], "5", "6"));
  expect(withNewer(list, pageOf([9], "9", "9"), "8")).toBe(list);
  expect(withOlder(list, pageOf([1], "1", "1"), "2")).toBe(list);
});

test("a long list loses its other end, which can be loaded again", () => {
  const full = listOf(pageOf(range(1000, 1001 - maxNotes), "801", "1000"));
  const older = withOlder(full, pageOf(range(800, 791), "791", "800"), "801");
  expect(ids(older)).toEqual(range(990, 791));
  expect(older).toMatchObject({ older: "791", newer: "990" });
  const back = withNewer(older, pageOf(range(1000, 991), "991", "1000"), "990");
  expect(ids(back)).toEqual(range(1000, 801));
  expect(back).toMatchObject({ older: "801", newer: "1000" });
});

test("the first notes of an empty list may have older ones", () => {
  const list = listOf(pageOf([], null, "6"));
  const longer = withNewer(list, pageOf([8, 7], "7", "8"), "6");
  expect(longer).toMatchObject({ older: "7", newer: "8" });
});
