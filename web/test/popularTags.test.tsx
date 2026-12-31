// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import type { Account, Page } from "../src/pagedata.gen";
import { accounts } from "./pages";
import {
  answers,
  asked,
  json,
  open,
  refusal,
  setUp,
  tearDown,
} from "./writing";

const page: Page = {
  name: "timeline",
  data: {
    name: "home",
    notes: { items: [], next: null, newer: null },
    first: true,
  } as Extract<Page, { name: "timeline" }>["data"],
};
const reads = () => asked.filter(({ what }) => what === at).length;
const panel = () => document.querySelector(".popular-tags");
const wait = (time: number) => act(() => vi.advanceTimersByTimeAsync(time));

let isWide = true;
let changed = () => {};
// What was heard of an account stays for the document. So each test has another
// one than the test before, and is an hour later.
let round = 0;
let account: Account;
let at: string;
beforeEach(() => {
  setUp();
  vi.useFakeTimers();
  isWide = true;
  vi.stubGlobal("matchMedia", () => ({
    get matches() {
      return isWide;
    },
    addEventListener: (_: string, listener: () => void) => {
      changed = listener;
    },
    removeEventListener: () => {},
  }));
  vi.setSystemTime(Date.now() + ++round * 3_600_000);
  account = { ...(accounts[round % 2] as Account), state: "active" };
  at = `GET /api/v1/accounts/${account.address}/hashtags`;
});
afterEach(async () => {
  await tearDown();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});
const show = (which = account) => open(page, undefined, which);

test("popular hashtags are asked for again after five minutes", async () => {
  answers.set(at, json({ items: [{ name: "one", users: 1 }] }));
  await show();
  expect(panel()?.querySelector("li")?.textContent).toBe("#one1 person");
  expect(panel()?.querySelector("a")?.href).toBe(
    `https://${account.address.split("@")[1]}/tags/one`,
  );
  answers.set(at, json({ items: [{ name: "two", users: 0 }] }));
  await wait(4 * 60_000);
  expect(reads()).toBe(1);
  await wait(90_000);
  expect(reads()).toBe(2);
  expect(panel()?.querySelector("li")?.textContent).toBe("#two");
  // What is known shows at once when the reader comes back to the account.
  await show();
  expect(panel()?.querySelector("li")?.textContent).toBe("#two");
  expect(reads()).toBe(2);
});

test("a server without popular hashtags says so, and a failure too", async () => {
  answers.set(at, refusal("server_unavailable", 502));
  await show();
  expect(panel()?.textContent).toContain("Because of server_unavailable.");
  await wait(30_000);
  expect(reads()).toBe(1);
  answers.set(at, json({ items: [] }));
  await wait(60_000);
  expect(reads()).toBe(2);
  expect(panel()?.textContent).toContain("None at the moment.");
});

test("nobody asks for hashtags where they do not show", async () => {
  answers.set(at, json({ items: [{ name: "one", users: 1 }] }));
  isWide = false;
  await show();
  await wait(120_000);
  expect(reads()).toBe(0);
  isWide = true;
  await act(async () => changed());
  expect(reads()).toBe(1);

  await show({ ...account, state: "disabled" });
  expect(panel()).toBeNull();
  await open(page, undefined, null as never);
  expect(panel()).toBeNull();
});
