// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test } from "vitest";

import { noteWith } from "../samples/notes";
import type { Note, Page, Reaction, UserReaction } from "../src/pagedata.gen";
import { bobOf } from "./pages";
import {
  answers,
  api,
  click,
  find,
  has,
  json,
  open,
  setUp,
  tearDown,
  text,
} from "./writing";

const given = (reaction: string, count: number, more = {}): Reaction => ({
  reaction,
  url: "",
  count,
  mine: false,
  usable: true,
  ...more,
});
const noteOf = (reactions: Reaction[]) =>
  noteWith({ id: "n1", text: "hello", author: bobOf("", "u2"), reactions });
const thread = (note: Note): Page => ({
  name: "note",
  data: {
    thread: { note, ancestors: [], replies: { items: [], next: null } },
    first: true,
  },
});
const users = (n: number): UserReaction[] =>
  Array.from({ length: n }, (_, i) => ({
    id: `r${i}`,
    user: bobOf("", `v${i}`),
    reaction: "👍",
  }));
const at = (reaction: string) =>
  `GET ${api}/notes/n1/reactions?reaction=${encodeURIComponent(reaction)}`;

beforeEach(setUp);
afterEach(tearDown);

const pageOf = (note: Note, reaction: string, items: UserReaction[]): Page => ({
  name: "note-reactions",
  data: { note, reaction, users: { items, next: null }, first: true },
});

test("the page shows all kinds, and with what each user reacted", async () => {
  const cat = given(":cat@.:", 1, { url: "https://m.example/cat.png" });
  const note = noteOf([given("👍", 3), cat]);
  // Some servers let a user have several.
  const [vic] = users(1);
  const all = [
    { ...vic, id: "a", reaction: ":cat@.:" },
    { ...vic, id: "b", reaction: "👍" },
  ] as UserReaction[];
  await open(pageOf(note, "", all));
  expect(document.title).toContain("Reactions to a note by @bob - mikao");
  const kinds = [...document.querySelectorAll(".kinds a")];
  expect(kinds.map(({ textContent }) => textContent)).toEqual([
    "All 4",
    "👍 3",
    " 1",
  ]);
  expect(kinds[0]?.getAttribute("aria-current")).toBe("page");
  expect(document.querySelectorAll(".user-item")).toHaveLength(2);
  expect(document.querySelector(".reacted img")?.getAttribute("alt")).toBe(
    ":cat:",
  );
  expect(text()).toContain("The server does not name everybody it counts.");

  await open(pageOf(note, ":cat@.:", all.slice(0, 1)));
  expect(document.querySelector(".kinds [aria-current]")?.textContent).toBe(
    " 1",
  );
  expect(document.querySelector(".reacted")).toBeNull();
  expect(text()).not.toContain("does not name everybody");
  await open(pageOf(note, "👍", []));
  expect(text()).toContain("The server does not say who they are.");
  await open(pageOf(noteOf([]), "", []));
  expect(text()).toContain("There is nobody yet.");
});

test("the page goes on, and has a link on the note's own page", async () => {
  const page = pageOf(noteOf([given("👍", 3)]), "👍", users(2));
  if (page.name === "note-reactions") page.data.users.next = "r1";
  await open(page);
  answers.set(
    `${at("👍")}&after=r1`,
    json({ items: [{ ...users(1)[0], id: "r9" }], next: null }),
  );
  await click("Show more");
  expect(document.querySelectorAll(".user-item")).toHaveLength(3);
  await open(thread(noteOf([given("👍", 3)])));
  const href = "/a/alice@misskey.example/notes/n1/reactions";
  expect(find("Who reacted to this note").getAttribute("href")).toBe(href);
  expect(find("Who reacted to it").getAttribute("href")).toBe(href);
  await open(thread(noteOf([])));
  expect(has("Who reacted to this note")).toBe(false);
});

test("a reaction that comes later does not look like one without a name", async () => {
  const note = noteOf([given("👍", 1)]);
  await open(pageOf(note, "", users(1)));
  // Somebody reacts, which the note shows at once and the list does not.
  answers.set(`PUT ${api}/notes/n1/reaction`, () => new Promise(() => {}));
  await act(async () =>
    document.querySelector<HTMLElement>(".reactions button")?.click(),
  );
  expect(document.querySelector(".kinds a")?.textContent).toBe("All 2");
  expect(text()).not.toContain("does not name everybody");
});
