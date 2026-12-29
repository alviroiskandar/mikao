// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test } from "vitest";

import { noteWith } from "../samples/notes";
import type { Note, Page, Reaction } from "../src/pagedata.gen";
import {
  answers,
  api,
  asked,
  click,
  find,
  has,
  json,
  open,
  refusal,
  setUp,
  tearDown,
  text,
  type,
} from "./writing";

const bob = { ...noteWith({}).author, id: "u2", username: "bob" };
const given = (
  reaction: string,
  count: number,
  changes: Partial<Reaction> = {},
): Reaction => ({
  reaction,
  url: "",
  count,
  mine: false,
  usable: true,
  ...changes,
});

const noteOf = (reactions: Reaction[], changes: Partial<Note> = {}) =>
  noteWith({ id: "n1", text: "hello", author: bob, reactions, ...changes });
const thread = (note: Note): Page => ({
  name: "note",
  data: {
    thread: { note, ancestors: [], replies: { items: [], next: null } },
    first: true,
  },
});

const items = () => [...document.querySelectorAll(".reactions li")];
/** Those one can click are in brackets, and one's own has a star. */
const shown = () =>
  items().map((item) => {
    const button = item.querySelector("button");
    const isMine = button?.getAttribute("aria-pressed") === "true";
    return `${button ? `[${item.textContent}]` : item.textContent}${isMine ? "*" : ""}`;
  });
const press = (index: number) =>
  act(async () => items()[index]?.querySelector("button")?.click());

const put = `PUT ${api}/notes/n1/reaction`;
const remove = `DELETE ${api}/notes/n1/reaction`;
/** The server answers with these reactions. */
const now = (reactions: Reaction[]) =>
  json({ account: "", note: noteOf(reactions) });
const changes = () =>
  asked
    .filter(({ what }) => !what.startsWith("GET"))
    .map(({ what, body }) =>
      what === put ? (body as { reaction: string }).reaction : what,
    );

beforeEach(setUp);
afterEach(tearDown);

test("a click adds the reaction of others, replaces one's own and removes it", async () => {
  await open(thread(noteOf([given("👍", 2), given("\u2764", 1)])));
  answers.set(put, now([given("👍", 3, { mine: true }), given("\u2764", 1)]));
  await press(0);
  expect(shown()).toEqual(["[👍 3]*", "[\u2764 1]"]);
  // The most frequent one comes first in the answer, but nothing moves.
  answers.set(put, now([given("\u2764", 2, { mine: true }), given("👍", 2)]));
  await press(1);
  expect(shown()).toEqual(["[👍 2]", "[\u2764 2]*"]);
  answers.set(remove, now([given("👍", 2), given("\u2764", 1)]));
  await press(1);
  expect(shown()).toEqual(["[👍 2]", "[\u2764 1]"]);
  // Nothing is removed before another one is added.
  expect(changes()).toEqual(["👍", "\u2764", remove]);
});

test("what is refused is undone, and a click waits for the one before", async () => {
  await open(thread(noteOf([given("👍", 2, { mine: true }), given("🎉", 1)])));
  let answer: (response: Response) => void = () => {};
  answers.set(put, () => new Promise((done) => (answer = done)));
  await press(1);
  expect(shown()).toEqual(["[👍 1]", "[🎉 2]*"]);
  await press(1);
  await press(0);
  await click("Remove Reaction");
  expect(changes()).toEqual(["🎉"]);
  await act(async () => answer(refusal("blocked", 403)() as Response));
  expect(shown()).toEqual(["[👍 2]*", "[🎉 1]"]);
  expect(text()).toContain("Because of blocked.");
});

test("custom emoji of the own server and of others", async () => {
  const cat = "https://m.example/cat.png";
  await open(
    thread(
      noteOf([
        given(":cat@.:", 3, { url: cat }),
        given(":cat@b.example:", 2, { ownUrl: cat }),
        given(":dog@b.example:", 1, { usable: false }),
      ]),
    ),
  );
  expect(shown()).toEqual(["[ 3]", "[:cat: 2]", ":dog: 1"]);
  answers.set(put, json({ account: "", note: null }));
  await press(1);
  expect(changes()).toEqual([":cat:"]);
  // It is the one of the own server, so that of the other one has not changed,
  // and cannot add another.
  expect(shown()).toEqual(["[ 4]*", ":cat: 2", ":dog: 1"]);
});

test("a heart is the same with and without its selector", async () => {
  await open(thread(noteOf([given("\u2764", 1)])));
  answers.set(`GET ${api}/emojis`, json({ items: [] }));
  answers.set(`GET ${api}/recent-emojis`, json({ items: [] }));
  let answer: (response: Response) => void = () => {};
  answers.set(put, () => new Promise((done) => (answer = done)));
  await click("React");
  await click("❤️ red heart love");
  expect(shown()).toEqual(["[\u2764 2]*"]);
  await act(async () => answer(Response.json({ account: "", note: null })));
});

test("the focus stays with the note when a reaction goes", async () => {
  await open(thread(noteOf([given("👍", 1, { mine: true })])));
  answers.set(remove, now([]));
  items()[0]?.querySelector("button")?.focus();
  await press(0);
  expect(shown()).toEqual([]);
  expect(document.activeElement?.closest(".note-actions")).not.toBeNull();
});

test("the server takes a heart where it does not accept a reaction", async () => {
  await open(thread(noteOf([given("🫠", 1)])));
  answers.set(put, now([given("🫠", 1), given("\u2764", 1, { mine: true })]));
  await press(0);
  expect(text()).toContain("The server took a heart instead.");
});

test("the picker begins with what was used last", async () => {
  const cat = { name: "cat", url: "https://m.example/cat.png" };
  answers.set(`GET ${api}/emojis`, json({ items: [cat] }));
  answers.set(
    `GET ${api}/recent-emojis`,
    json({ items: ["🪿", ":gone:", ":cat:"] }),
  );
  answers.set(put, json({ account: "", note: null }));
  const recent = () =>
    [...(document.querySelector(".emoji-row")?.children ?? [])].map(
      (button) => button.getAttribute("aria-label")?.split(" ")[0],
    );
  // Another test may have asked for the list already, as a document would.
  await open(thread(noteOf([given("🎉", 1)], { id: "n1" })));
  await click("React");
  const before = recent();
  expect(before).not.toContain(":gone:");
  await type("Search", "rocket");
  await click("🚀 rocket launch");
  expect(has("Remove Reaction")).toBe(true);
  await press(0);
  await click("React");
  expect(recent().slice(0, 2)).toEqual(["🎉", "🚀"]);
  expect(find("React").getAttribute("aria-expanded")).toBe("true");
});
