// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { times } from "../src/notes/WhoReacted";
import type { Note, Page, Reaction, UserReaction } from "../src/pagedata.gen";
import { bobOf } from "./pages";
import {
  answers,
  api,
  asked,
  click,
  find,
  has,
  json,
  open,
  setUp,
  tearDown,
} from "./writing";

const given = (reaction: string, count: number, more = {}): Reaction => ({
  reaction,
  url: "",
  count,
  mine: false,
  usable: true,
  ...more,
});
const noteOf = (reactions: Reaction[], more: Partial<Note> = {}) =>
  noteWith({
    id: "n1",
    text: "hello",
    author: bobOf("", "u2"),
    reactions,
    ...more,
  });
const thread = (note: Note): Page => ({
  name: "note",
  data: {
    thread: { note, ancestors: [], replies: { items: [], next: null } },
    first: true,
  },
});
const users = (n: number, reaction = "👍"): UserReaction[] =>
  Array.from({ length: n }, (_, i) => ({
    id: `r${i}`,
    user: { ...bobOf("", `v${i}`), name: `Vic ${i}` },
    reaction,
  }));
const at = (reaction: string) =>
  `GET ${api}/notes/n1/reactions?reaction=${encodeURIComponent(reaction)}`;
const reads = () =>
  asked.filter(({ what }) => what.includes("/reactions?")).length;

const popup = () => document.querySelector(".who-reacted");
const named = () =>
  [...(popup()?.querySelectorAll(".name") ?? [])].map((n) => n.textContent);
const item = (index = 0) =>
  document.querySelectorAll(".reactions li")[index] as HTMLElement;
/** React hears of entering through "over". */
const point = (to: Element, from: Element | null, type = "mouse") =>
  act(async () => {
    const event = (name: string, relatedTarget: Element | null) =>
      Object.assign(new MouseEvent(name, { bubbles: true, relatedTarget }), {
        pointerType: type,
      });
    from?.dispatchEvent(event("pointerout", to));
    to.dispatchEvent(event("pointerover", from));
  });
const wait = (time: number) => act(() => vi.advanceTimersByTimeAsync(time));

let round = 0;
beforeEach(() => {
  setUp();
  vi.useFakeTimers();
  // Answers are kept from one test to the next.
  vi.setSystemTime(Date.now() + ++round * 2 * times.kept);
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
});
afterEach(async () => {
  await tearDown();
  vi.useRealTimers();
});

test("resting on a reaction shows who gave it", async () => {
  answers.set(at("👍"), json({ items: users(3), next: null }));
  await open(thread(noteOf([given("👍", 3)])));
  await point(item(), document.body);
  await wait(times.pause - 50);
  expect(reads()).toBe(0);
  await wait(100);
  expect(named()).toEqual(["Vic 0", "Vic 1", "Vic 2"]);
  expect(popup()?.textContent).toContain("React with 👍");
  expect(find("All reactions").getAttribute("href")).toBe(
    "/a/alice@misskey.example/notes/n1/reactions",
  );

  // The pointer can go into it, and it closes once it has left both.
  await point(popup() as Element, item());
  await wait(times.leave * 2);
  expect(popup()).not.toBeNull();
  await point(document.body, popup());
  await wait(times.leave + 50);
  expect(popup()).toBeNull();

  // The answer is good for a while.
  await point(item(), document.body);
  await wait(times.pause + 50);
  expect(named()).toHaveLength(3);
  expect(reads()).toBe(1);
});

test("passing over reactions asks nobody, and neither does a finger", async () => {
  await open(thread(noteOf([given("👍", 3), given("🎉", 1)])));
  await point(item(0), document.body);
  await wait(100);
  await point(item(1), item(0));
  await wait(100);
  await point(document.body, item(1));
  await wait(1000);
  await point(item(0), document.body, "touch");
  await wait(1000);
  expect(reads()).toBe(0);
  expect(popup()).toBeNull();
});

test("many users, fewer than are counted, and none", async () => {
  answers.set(at("👍"), json({ items: users(30), next: "r9" }));
  answers.set(at("🎉"), json({ items: users(2), next: null }));
  answers.set(at("🌷"), json({ items: [], next: null }));
  const note = noteOf([given("👍", 2000), given("🎉", 5), given("🌷", 1)]);
  await open(thread(note));
  await point(item(0), document.body);
  await wait(400);
  expect(named()).toHaveLength(10);
  expect(has("and 1990 more")).toBe(true);
  // There is no telling whether more of them exist.
  await point(item(1), item(0));
  await wait(400);
  expect(named()).toHaveLength(2);
  expect(popup()?.textContent).not.toContain("more");
  await point(item(2), item(1));
  await wait(400);
  expect(popup()?.textContent).toContain("The server does not say who.");
});

test("one's own reaction is there at once after it was added", async () => {
  answers.set(at("👍"), json({ items: users(1), next: null }));
  await open(thread(noteOf([given("👍", 1)])));
  await point(item(), document.body);
  await wait(400);
  expect(named()).toHaveLength(1);
  let answer: (response: Response) => void = () => {};
  answers.set(
    `PUT ${api}/notes/n1/reaction`,
    () => new Promise((done) => (answer = done)),
  );
  await act(async () => item().querySelector("button")?.click());
  // The server does not know of it yet.
  await wait(100);
  expect(named()).toHaveLength(1);
  answers.set(at("👍"), json({ items: users(2), next: null }));
  await act(async () =>
    answer(
      Response.json({
        account: "",
        note: noteOf([given("👍", 2, { mine: true })]),
      }),
    ),
  );
  await wait(100);
  expect(popup()?.textContent).toContain("Remove your reaction");
  expect(named()).toHaveLength(2);
});

test("the popup goes with the last reaction, and does not come back", async () => {
  answers.set(at("🌵"), json({ items: users(1), next: null }));
  await open(thread(noteOf([given("🌵", 1, { mine: true })])));
  await point(item(), document.body);
  await wait(400);
  const answer = (reactions: Reaction[]) =>
    json({ account: "", note: noteOf(reactions) });
  answers.set(`DELETE ${api}/notes/n1/reaction`, answer([]));
  await act(async () => item().querySelector("button")?.click());
  expect(popup()).toBeNull();
  answers.set(`GET ${api}/emojis`, json({ items: [] }));
  answers.set(`GET ${api}/recent-emojis`, json({ items: ["🌵"] }));
  answers.set(
    `PUT ${api}/notes/n1/reaction`,
    answer([given("🌵", 1, { mine: true })]),
  );
  await click("React");
  await wait(50);
  await act(async () => {
    document.querySelector<HTMLElement>(".emoji-row button")?.click();
  });
  expect(item().textContent).toBe("🌵 1");
  await wait(1000);
  expect(popup()).toBeNull();
});

test("the number of more users is what the server names", async () => {
  answers.set(at("🍀"), json({ items: users(12), next: null }));
  await open(thread(noteOf([given("🍀", 14)])));
  await point(item(), document.body);
  await wait(400);
  expect(has("and 2 more")).toBe(true);
});

test("a refusal shows quietly, and the escape key closes the popup", async () => {
  answers.set(at("👍"), () =>
    Response.json(
      { error: { code: "refused", message: "The server refuses." } },
      { status: 403 },
    ),
  );
  await open(thread(noteOf([given("👍", 1)])));
  await point(item(), document.body);
  await wait(400);
  expect(popup()?.textContent).toContain("The server refuses.");
  expect(document.querySelector("[role=alert]")).toBeNull();
  await act(async () => {
    document.body.dispatchEvent(
      new KeyboardEvent("keydown", { key: "Escape", bubbles: true }),
    );
  });
  expect(popup()).toBeNull();
});
