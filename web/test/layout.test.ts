import { readFileSync } from "node:fs";
import { expect, test } from "vitest";

import {
  add,
  type Change,
  columnFor,
  columnsOf,
  fitWidth,
  kindsFor,
  limits,
  move,
  pathOfColumn,
  put,
  remove,
  resize,
  setQuiet,
  setShare,
  stackLeft,
  userNamed,
} from "../src/advanced/layout";
import { targetAt } from "../src/advanced/useDrag";
import { chooseLive } from "../src/advanced/useStreams";
import type { ColumnLayout } from "../src/pagedata.gen";
import { everything, noWriting } from "./pages";

/** Makes a layout of "ab c": a above b, and c beside them. */
const layoutOf = (text: string): ColumnLayout => ({
  version: 1,
  quiet: [],
  places: text
    .split(" ")
    .filter(Boolean)
    .map((ids) => ({
      width: 340,
      columns: [...ids].map((id) => ({
        id,
        connection: "1",
        kind: "home",
        user: "",
        share: limits.parts / ids.length,
      })),
    })),
});
const textOf = ({ places }: ColumnLayout) =>
  places.map(({ columns }) => columns.map(({ id }) => id).join("")).join(" ");
const after = (text: string, change: Change) => textOf(change(layoutOf(text)));

test.each([
  ["a b c", move("b", "left"), "b a c"],
  ["a b c", move("b", "right"), "a c b"],
  ["a b c", move("a", "left"), "a b c"],
  ["a b c", move("c", "right"), "a b c"],
  ["ab c", move("b", "left"), "b a c"],
  ["ab c", move("a", "right"), "b a c"],
  ["ab c", move("b", "right"), "a b c"],
  ["abc", move("b", "up"), "bac"],
  ["abc", move("b", "down"), "acb"],
  ["abc", move("a", "up"), "abc"],
  ["a b c", stackLeft("c"), "a bc"],
  ["a b c", stackLeft("a"), "a b c"],
  ["ab c", stackLeft("c"), "abc"],
  ["abcd e", stackLeft("e"), "abcd e"],
  ["a b c", put("a", "right", "c"), "b c a"],
  ["a b c", put("c", "above", "a"), "ca b"],
  ["a b c", put("a", "right", "a"), "a b c"],
  ["a b c", put("a", "left", "b"), "a b c"],
  ["ab c", put("a", "below", "b"), "ba c"],
  ["ab c", put("c", "left", "b"), "c ab"],
  ["a bc", remove("b"), "a c"],
  ["a b", remove("a"), "b"],
  ["a b", remove("x"), "a b"],
])("%s becomes %#", (before, change, wanted) => {
  expect(after(before, change)).toBe(wanted);
  const layout = layoutOf(before);
  // A change that changes nothing says so.
  if (before === wanted) expect(change(layout)).toBe(layout);
});

test("the shares of a place always fill it", () => {
  let layout = layoutOf("ab c d e");
  for (const id of ["c", "d", "e"]) layout = stackLeft(id)(layout);
  for (const { columns } of layout.places) {
    const sum = columns.reduce((sum, { share }) => sum + share, 0);
    expect(sum).toBe(limits.parts);
  }
  expect(textOf(layout)).toBe("abcd e");
});

test("a new column goes beside another one or to the end", () => {
  const column = {
    id: "x",
    connection: "1",
    kind: "local",
    user: "",
  } as const;
  expect(after("a b", add(column))).toBe("a b x");
  expect(after("a b", add(column, "a"))).toBe("a x b");
  // The other one may be gone by now.
  expect(after("a b", add(column, "z"))).toBe("a b x");
  expect(after("a x", add(column))).toBe("a x");
  const full = layoutOf([..."abcdefghijklmnopqrst"].join(" "));
  expect(columnsOf(full)).toHaveLength(limits.columns);
  expect(add(column)(full)).toBe(full);
});

test("sizes stay within their limits", () => {
  expect([1, 349, 351, 5000].map(fitWidth)).toEqual([280, 340, 360, 800]);
  const layout = layoutOf("ab c");
  expect(resize("a", 500)(layout).places[0]?.width).toBe(500);
  expect(resize("a", 341)(layout)).toBe(layout);
  const shares = (change: Change) =>
    change(layout).places[0]?.columns.map(({ share }) => share);
  expect(shares(setShare("a", 8))).toEqual([8, 4]);
  expect(shares(setShare("a", 99))).toEqual([11, 1]);
  expect(shares(setShare("a", -5))).toEqual([1, 11]);
  expect(setShare("b", 8)(layout)).toBe(layout);
});

test("every width and share has a class", () => {
  const css = readFileSync("src/advanced/columns.css", "utf8");
  const numbers = (name: string) =>
    [
      ...css.matchAll(
        new RegExp(`\\.${name}-(\\d+) \\{\\s+[a-z-]+: (\\d+)`, "g"),
      ),
    ].map(([, inName, value]) => {
      expect(value).toBe(inName);
      return Number(value);
    });
  const { min, max, step } = limits.width;
  expect(numbers("w")).toEqual(
    Array.from({ length: (max - min) / step + 1 }, (_, i) => min + i * step),
  );
  expect(numbers("share")).toEqual(
    Array.from({ length: limits.parts }, (_, i) => i + 1),
  );
});

test("accounts are made quiet and live again", () => {
  const layout = layoutOf("a");
  const quiet = setQuiet("1", true)(layout);
  expect(quiet.quiet).toEqual(["1"]);
  expect(setQuiet("1", true)(quiet)).toBe(quiet);
  expect(setQuiet("1", false)(quiet).quiet).toEqual([]);
});

test("pages and columns lead to each other", () => {
  for (const path of ["/home", "/notifications", "/users/bob@a.example"]) {
    const column = columnFor(path);
    expect(column && pathOfColumn(column)).toBe(path);
  }
  expect(columnFor("/home?until=n1")).toEqual({ kind: "home", user: "" });
  for (const path of ["/notes/n1", "/users/bob/followers", "/compose", "/x"]) {
    expect(columnFor(path)).toBeNull();
  }
  expect(kindsFor({ can: everything })).toContain("social");
  expect(kindsFor({ can: noWriting })).not.toContain("social");
  expect(kindsFor({ can: noWriting })).not.toContain("scheduled");
});

test.each([
  ["bob", "bob"],
  [" @bob ", "bob"],
  ["@Bob@Other.Example", "Bob@other.example"],
  ["bob@misskey.example", "bob"],
  ["bob@other.example:3000", "bob@other.example:3000"],
  ["", null],
  ["bob smith", null],
  ["bob@", null],
  ["a/b", null],
  ["bob@a@b", null],
])("the user %j is %j", (text, name) => {
  expect(userNamed(text, "misskey.example")).toBe(name);
});

test("too many accounts: those on the screen are live first", () => {
  const all = ["a", "b", "c", "d"];
  const set = (...ids: string[]) => new Set(ids);
  expect(chooseLive([...all, "a"], set(), set(), 8)).toEqual(all);
  expect(chooseLive(all, set(), set(), 2)).toEqual(["a", "b"]);
  expect(chooseLive(all, set("d"), set("b", "c"), 2)).toEqual(["b", "d"]);
  // One that is live already is not given up without need.
  expect(chooseLive(all, set(), set("c"), 2)).toEqual(["a", "c"]);
});

test("a column goes where the pointer is", () => {
  const box = (id: string, left: number, top: number, bottom: number) => ({
    id,
    rect: { left, right: left + 100, top, bottom },
  });
  const places = [
    [box("a", 0, 0, 100), box("b", 0, 100, 200)],
    [box("c", 100, 0, 200)],
  ];
  const at = (x: number, y: number, fits = true) =>
    targetAt(x, y, places, () => fits);
  expect(at(10, 150)).toEqual({ id: "a", side: "left" });
  expect(at(90, 10)).toEqual({ id: "a", side: "right" });
  expect(at(50, 10)).toEqual({ id: "a", side: "above" });
  expect(at(50, 120)).toEqual({ id: "b", side: "above" });
  expect(at(50, 190)).toEqual({ id: "b", side: "below" });
  expect(at(900, 20)).toEqual({ id: "c", side: "right" });
  expect(at(50, 10, false)).toBeNull();
  // Where it cannot be stacked, it goes beside.
  expect(targetAt(160, 10, places, ({ side }) => side === "right")).toEqual({
    id: "c",
    side: "right",
  });
});
