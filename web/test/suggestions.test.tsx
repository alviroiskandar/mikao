// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { nameAt } from "../src/notes/nameAt";
import { times } from "../src/notes/useSuggestions";
import type { MisskeyUser, Page } from "../src/pagedata.gen";
import { limits } from "./pages";
import {
  answers,
  api,
  asked,
  field,
  json,
  open,
  setUp,
  tearDown,
} from "./writing";

test.each([
  ["@", ""],
  ["hi @bo", "bo"],
  ["@bob@miss", "bob@miss"],
  ["(@bob@", "bob@"],
  ["こんにちは、@bob", "bob"],
  ["a\n@b", "b"],
  ["me@example", null],
  ["https://a.example/@bob", null],
  ["https://a.example/?q=@bob", null],
  ["@bob ", null],
  ["@bob@a b", null],
  ["@@bob", null],
  ["a.@bob", null],
  ["@ボブ", null],
])("the name at the end of %j", (text, name) => {
  for (const like of ["misskey", "mastodon"] as const) {
    expect(nameAt(text, text.length, like)?.name ?? null).toBe(name);
  }
});

test("only the name at the cursor counts, and not a part of one", () => {
  expect(nameAt("@ann and @bob", 4, "misskey")).toEqual({
    from: 0,
    to: 4,
    name: "ann",
  });
  expect(nameAt("@ann and @bob", 3, "misskey")).toBeNull();
  // Only Misskey has names right after such letters.
  expect(nameAt("ねえ@bob", 6, "misskey")?.name).toBe("bob");
  expect(nameAt("ねえ@bob", 6, "mastodon")).toBeNull();
});

const user = (username: string, host = "", name = ""): MisskeyUser => ({
  id: `${username}@${host}`,
  username,
  host,
  name,
  avatarUrl: "",
  isBot: false,
  emojis: {},
});
const page: Page = {
  name: "compose",
  data: {
    composer: { ...limits, textLimit: 100, fileLimit: 100, target: null },
  },
};
const at = (name: string) =>
  `GET ${api}/suggestions?name=${encodeURIComponent(name)}`;
const options = () =>
  [...document.querySelectorAll("[role=option] small")].map(
    ({ textContent }) => textContent,
  );
const active = () => {
  const id = field("Text").getAttribute("aria-activedescendant");
  return id && document.getElementById(id)?.querySelector("small")?.textContent;
};

/** Writes the whole text, with the cursor at its end. */
const write = (text: string, composing = false) =>
  act(async () => {
    const input = field("Text") as unknown as HTMLTextAreaElement;
    input.focus();
    Object.getOwnPropertyDescriptor(
      HTMLTextAreaElement.prototype,
      "value",
    )?.set?.call(input, text);
    input.setSelectionRange(text.length, text.length);
    input.dispatchEvent(
      new InputEvent("input", { bubbles: true, isComposing: composing }),
    );
    // React hears of the selection through keys.
    input.dispatchEvent(
      new KeyboardEvent("keyup", { bubbles: true, isComposing: composing }),
    );
  });
const press = (key: string, more = {}) =>
  act(async () => {
    field("Text").dispatchEvent(
      new KeyboardEvent("keydown", {
        key,
        bubbles: true,
        cancelable: true,
        ...more,
      }),
    );
    await vi.advanceTimersByTimeAsync(20);
  });
const wait = () => act(() => vi.advanceTimersByTimeAsync(times.pause + 10));
const searches = () =>
  asked.filter(({ what }) => what.includes("/suggestions")).length;

beforeEach(async () => {
  setUp();
  vi.useFakeTimers();
  // Answers are kept for a while, also from one test to the next.
  vi.setSystemTime(Date.now() + 10 * times.kept);
  answers.set(
    at("bo"),
    json({ items: [user("bob"), user("bo", "a.example")] }),
  );
  answers.set(at("bob"), json({ items: [user("bob")] }));
});
afterEach(async () => {
  await tearDown();
  vi.useRealTimers();
});

test("users are suggested after a pause, and chosen with the keys", async () => {
  await open(page);
  await write("hi @");
  await write("hi @b");
  await write("hi @bo");
  expect(searches()).toBe(0);
  await wait();
  expect(searches()).toBe(1);
  expect(options()).toEqual(["@bob", "@bo@a.example"]);
  expect(active()).toBe("@bob");
  await press("ArrowDown");
  expect(active()).toBe("@bo@a.example");
  await press("ArrowDown");
  expect(active()).toBe("@bob");
  await press("ArrowUp");
  await press("Enter");
  expect(field("Text").value).toBe("hi @bo@a.example ");
  expect(options()).toEqual([]);
});

test("the mouse chooses, too, and the escape key closes the list", async () => {
  await open(page);
  await write("@bo");
  await wait();
  await press("Escape");
  expect(options()).toEqual([]);
  await write("@bob");
  await wait();
  expect(options()).toEqual([]);
  // The next name is another one.
  await write("@bob @bo");
  await wait();
  await act(async () => {
    document.querySelector<HTMLElement>("[role=option]")?.click();
    await vi.advanceTimersByTimeAsync(20);
  });
  expect(field("Text").value).toBe("@bob @bob ");
});

test("whoever has written the name ends the line, and input goes on", async () => {
  await open(page);
  await write("@bob");
  await wait();
  expect(options()).toEqual(["@bob"]);
  await press("Enter");
  expect(field("Text").value).toBe("@bob");
  // While characters are composed, nothing is suggested or chosen.
  await write("@bo", true);
  await press("Enter", { isComposing: true });
  expect(field("Text").value).toBe("@bo");
});

test("a name that is written in full comes first", async () => {
  answers.set(at("ann"), json({ items: [user("anna"), user("ann")] }));
  await open(page);
  await write("@ann");
  await wait();
  expect(options()).toEqual(["@ann", "@anna"]);
});

test("an old answer and a failure change nothing", async () => {
  let answer: (response: Response) => void = () => {};
  answers.set(at("bo"), () => new Promise((done) => (answer = done)));
  answers.set(at("bobx"), () => Response.json({}, { status: 500 }));
  await open(page);
  await write("@bo");
  await wait();
  await write("@bobx");
  await act(async () => answer(Response.json({ items: [user("bob")] })));
  await wait();
  expect(options()).toEqual([]);
  expect(document.querySelector("[role=alert]")).toBeNull();
});
