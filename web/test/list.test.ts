import { expect, test } from "vitest";

import { noteWith } from "../samples/notes";
import {
  listOf,
  maxNotes,
  type NoteList,
  withAnswer,
  withArrived,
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

test("ids that are numbers can get longer", () => {
  const list = listOf(pageOf([9, 8], "8", "9"));
  const [ten, seven] = pageOf([10, 7], null, null).items;
  const longer = withArrived(
    list,
    [ten, seven] as NotePage["items"],
    () => true,
  );
  expect(longer && ids(longer)).toEqual([10, 9, 8]);
  expect(longer).toMatchObject({ older: "8", newer: "10" });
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

const renewing = {
  keepsNewer: false,
  isInUse: () => false,
  isNeeded: () => false,
};

test("an answer takes the place of the beginning of a list", () => {
  const list = listOf(pageOf([9, 8, 7, 6, 5], "4", "9"));
  const page = pageOf([11, 10, 8, 7], "7", "11");
  const next = withAnswer(list, page, null, renewing);
  // 9 is gone. Nothing is known of 6 and 5.
  expect(next && ids(next.list)).toEqual([11, 10, 8, 7, 6, 5]);
  expect(next?.list).toMatchObject({ older: "4", newer: "11", cut: false });
  expect(next?.old).toEqual(["6", "5"]);
  expect(next?.list.notes[2]).toBe(page.items[2]);
});

test("an answer leaves no gap", () => {
  const list = listOf(pageOf([6, 5], "5", "6"));
  expect(withAnswer(list, pageOf([9, 8], "8", "9"), null, renewing)).toBeNull();
  expect(withAnswer(list, pageOf([], "3", null), null, renewing)).toBeNull();
  // Unless it has everything there is.
  const all = withAnswer(list, pageOf([9, 8], null, "9"), null, renewing);
  expect(all && ids(all.list)).toEqual([9, 8]);
  expect(all?.list.older).toBeNull();
});

test("what the server may not know yet stays, and so does what is in use", () => {
  const list = listOf(pageOf([9, 8, 7, 6], "6", "9"));
  const page = pageOf([8, 6], "6", "8");
  const recent = withAnswer(list, page, null, {
    ...renewing,
    keepsNewer: true,
  });
  expect(recent && ids(recent.list)).toEqual([9, 8, 6]);
  expect(recent?.list.newer).toBe("9");
  const used = withAnswer(list, page, null, {
    ...renewing,
    isInUse: (id) => id === "7",
  });
  expect(used && ids(used.list)).toEqual([8, 7, 6]);
});

test("an answer can take the place of a part further down", () => {
  const list = listOf(pageOf([9, 8, 7, 6, 5, 4], "4", "9"));
  const next = withAnswer(list, pageOf([7, 5], "5", "7"), "8", renewing);
  expect(next && ids(next.list)).toEqual([9, 8, 7, 5, 4]);
  expect(next?.list).toMatchObject({ older: "4", newer: "9" });
  expect(next?.old).toEqual(["4"]);
  expect(withAnswer(list, pageOf([3], "3", "3"), "99", renewing)).toBeNull();
});

test("a long list loses its end only below what is on the screen", () => {
  const full = listOf(pageOf(range(1000, 1001 - maxNotes), "801", "1000"));
  const page = pageOf(range(1010, 990), "990", "1010");
  const short = withAnswer(full, page, null, renewing);
  expect(short && ids(short.list)).toEqual(range(1010, 811));
  expect(short?.list.older).toBe("811");
  const needed = withAnswer(full, page, null, {
    ...renewing,
    isNeeded: (id) => Number(id) >= 805,
  });
  expect(needed && ids(needed.list)).toEqual(range(1010, 805));
});

test("numbers that get longer are compared as numbers", () => {
  const list = listOf(pageOf([100, 99], "98", "100"));
  const next = withAnswer(
    list,
    pageOf([101, 100], "100", "101"),
    null,
    renewing,
  );
  expect(next && ids(next.list)).toEqual([101, 100, 99]);
});
