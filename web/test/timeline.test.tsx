// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { App } from "../src/App";
import { pace } from "../src/live/useNewest";
import type { NotePage, Page, View } from "../src/pagedata.gen";
import { accounts, connection, reader } from "./pages";

const alice = accounts[0] as View["accounts"][0];
const base = "/a/alice@misskey.example";
const api = "/api/v1/accounts/alice@misskey.example";

const viewOf = (page: Page): View => ({
  theme: "system",
  user: reader("alice"),
  page,
  account: alice,
  accounts,
});
const pageOf = (
  ids: string[],
  next: string | null = null,
  newer: string | null = ids[0] ?? null,
): NotePage => ({
  items: ids.map((id) => noteWith({ id, text: `text ${id}` })),
  next,
  newer,
});
const timeline = (notes: NotePage) =>
  viewOf({ name: "timeline", data: { name: "home", notes, first: true } });
const thread = (id: string) =>
  viewOf({
    name: "note",
    data: {
      thread: {
        note: noteWith({ id, text: `text ${id}`, repliesCount: 2 }),
        ancestors: [],
        replies: {
          items: [
            { note: noteWith({ id: "r1", repliesCount: 1 }), replies: null },
          ],
          next: "r1",
        },
      },
      first: true,
    },
  });

let root: Root;
const leave = vi.fn();
/** Answers by URL. A test fails if another one is asked. */
let answers: Record<string, () => Response>;
const asked = vi.fn((url: string) => {
  const answer = answers[url];
  if (answer === undefined) throw new Error(`unexpected: ${url}`);
  return answer();
});

const json =
  (body: unknown, status = 200) =>
  () =>
    Response.json(body, { status });

async function open(view: View) {
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () => root.render(<App view={view} leave={leave} />));
  // There is no stream in these tests, so that one may ask after a while.
  await act(() => new Promise((done) => setTimeout(done, 5)));
}

beforeEach(() => {
  pace.patience = 0;
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", async (url: string) => asked(url));
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("scrollBy", vi.fn());
  history.replaceState(null, "", `${base}/home`);
  document.body.innerHTML = '<div id="root"></div>';
  answers = {};
  asked.mockClear();
  leave.mockClear();
});

afterEach(async () => {
  await act(async () => root.unmount());
});

const shown = () =>
  [...document.querySelectorAll(".notes [data-anchor], .notes[data-anchor]")]
    .concat([...document.querySelectorAll(".thread-note")])
    .map((element) => element.getAttribute("data-anchor"));

async function click(label: string, init: MouseEventInit = {}) {
  const link = [...document.querySelectorAll("a, button")].find(
    (element) => element.textContent === label,
  );
  if (link === undefined) throw new Error(`no "${label}"`);
  // jsdom cannot load documents.
  addEventListener("click", (event) => event.preventDefault(), { once: true });
  await act(async () => {
    link.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true, ...init }),
    );
  });
  return link;
}

async function goBack() {
  await act(async () => {
    const popped = new Promise((done) =>
      addEventListener("popstate", done, { once: true }),
    );
    history.back();
    await popped;
  });
}

/** Follows the link to a note, and comes back. */
async function visitNote(id: string) {
  answers[`/api/v1/pages${base}/notes/${id}`] = json(thread(id));
  await act(async () =>
    document
      .querySelector<HTMLAnchorElement>(`a[href="${base}/notes/${id}"]`)
      ?.click(),
  );
  expect(location.pathname).toBe(`${base}/notes/${id}`);
}

test("notes are added in both directions, and links work without it", async () => {
  await open(timeline(pageOf(["n5", "n4"], "n4")));
  answers[`${api}/timelines/home?until=n4`] = json(pageOf(["n3"], "n3"));
  answers[`${api}/timelines/home?since=n5`] = json(pageOf(["n7", "n6"]));
  const older = await click("Show older notes");
  expect(older.getAttribute("href")).toBe(`${base}/home?until=n3`);
  const newer = await click("Show newer notes");
  expect(newer.getAttribute("href")).toBe(`${base}/home?since=n7`);
  expect(shown()).toEqual(["n7", "n6", "n5", "n4", "n3"]);
  expect(document.querySelector("[role=status]")?.textContent).toBe(
    "2 newer notes above.",
  );

  answers[`${api}/timelines/home?since=n7`] = json(pageOf([], null, "n7"));
  await click("Show newer notes");
  expect(document.querySelector("[role=status]")?.textContent).toBe(
    "There is nothing newer.",
  );
  answers[`${api}/timelines/home?until=n3`] = json(pageOf([]));
  await click("Show older notes");
  expect(document.body.textContent).toContain("There are no older notes.");

  // The browser opens a tab by itself.
  asked.mockClear();
  await click("Show newer notes", { ctrlKey: true });
  expect(asked).not.toHaveBeenCalled();
  expect(location.pathname + location.search).toBe(`${base}/home`);
});

test("a failure is told beside the link, and the notes stay", async () => {
  await open(timeline(pageOf(["n5"], "n5")));
  const error = { code: "server_unavailable", message: "It is down." };
  answers[`${api}/timelines/home?until=n5`] = json({ error }, 503);
  await click("Show older notes");
  expect(document.querySelector("[role=alert]")?.textContent).toBe(
    "It is down.",
  );
  expect(shown()).toEqual(["n5"]);
  const ended = { code: "not_logged_in", message: "You are not logged in." };
  answers[`${api}/timelines/home?until=n5`] = json({ error: ended }, 401);
  await click("Show older notes");
  expect(leave).toHaveBeenCalledWith(location.href);
});

test("after going back, the timeline is as it was, without asking the server", async () => {
  await open(timeline(pageOf(["n5", "n4"], "n4")));
  answers[`${api}/timelines/home?until=n4`] = json(pageOf(["n3"], "n3"));
  await click("Show older notes");
  await visitNote("n3");
  expect(shown()).toEqual(["r1", "n3"]);

  asked.mockClear();
  answers[api] = json(connection);
  await goBack();
  expect(asked.mock.calls).toEqual([[api]]);
  expect(shown()).toEqual(["n5", "n4", "n3"]);
  expect(document.title).toContain("Home");

  // It is gone when one goes there by a link.
  answers[`/api/v1/pages${base}/home`] = json(timeline(pageOf(["n9"])));
  await click("Home");
  expect(shown()).toEqual(["n9"]);
  // But the earlier entry of the history still has it.
  await goBack();
  expect(shown()).toEqual(["n5", "n4", "n3"]);
});

test.each([
  ["it was disabled", { ...connection, state: "disabled" }, 200],
  ["another user has connected it", { ...connection, id: "7" }, 200],
  ["it is gone", { error: { code: "not_found", message: "Gone." } }, 404],
])("nothing kept shows for an account if %s", async (_, answer, status) => {
  await open(timeline(pageOf(["n5"])));
  await visitNote("n5");
  answers[api] = json(answer, status);
  answers[`/api/v1/pages${base}/home`] = json(timeline(pageOf(["n9"])));
  await goBack();
  expect(shown()).toEqual(["n9"]);
});

test("nothing kept shows after the session has ended", async () => {
  await open(timeline(pageOf(["n5"])));
  await visitNote("n5");
  const error = { code: "not_logged_in", message: "You are not logged in." };
  answers[api] = json({ error }, 401);
  await goBack();
  expect(leave).toHaveBeenCalledWith(
    new URL(`${base}/home`, location.href).href,
  );
  expect(shown()).toEqual(["r1", "n5"]);
  // Not even where the browser could keep it for longer.
  expect(
    JSON.stringify([{ ...localStorage }, { ...sessionStorage }]),
  ).not.toContain("n5");
  expect(JSON.stringify(history.state)).not.toContain("n5");
});

test("a document that the browser had put aside is loaded again", async () => {
  await open(timeline(pageOf(["n5"])));
  const reload = vi.fn();
  vi.stubGlobal("location", { ...location, reload });
  const event = new Event("pageshow");
  dispatchEvent(event);
  expect(reload).not.toHaveBeenCalled();
  dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
  expect(reload).toHaveBeenCalled();
  vi.unstubAllGlobals();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
});

test("replies are added where they belong", async () => {
  history.replaceState(null, "", `${base}/notes/n1`);
  await open(thread("n1"));
  const nested = {
    items: [{ note: noteWith({ id: "r2", repliesCount: 1 }), replies: null }],
    next: null,
  };
  answers[`${api}/notes/r1/replies`] = json(nested);
  const link = await click("Show 1 reply");
  expect(asked).toHaveBeenCalledTimes(1);
  expect(link.isConnected).toBe(false);
  expect(document.querySelector(".nested [data-anchor=r2]")).not.toBeNull();

  answers[`${api}/notes/n1/replies?after=r1`] = json({
    items: [
      { note: noteWith({ id: "r1" }), replies: null },
      { note: noteWith({ id: "r3" }), replies: null },
    ],
    next: null,
  });
  await click("Show more replies");
  expect(shown()).toEqual(["r1", "r2", "r3", "n1"]);
});

test("the page of a server's problem loads again on request", async () => {
  await open(
    viewOf({
      name: "server-problem",
      data: { code: "server_unavailable", message: "Down.", retryAt: null },
    }),
  );
  expect(document.title).toContain("A problem with the server");
  answers[`/api/v1/pages${base}/home`] = json(timeline(pageOf(["n1"])));
  await click("Try again");
  expect(shown()).toEqual(["n1"]);
});
