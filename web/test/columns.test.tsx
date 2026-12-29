// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { App } from "../src/App";
import { limits } from "../src/cache";
import { times } from "../src/live/stream";
import type {
  Account,
  Column,
  ColumnLayout,
  Page,
  StreamMessage,
  View,
} from "../src/pagedata.gen";
import { accounts, limits as composerLimits, noWriting, reader } from "./pages";

const alice = accounts[0] as Account;
const bob: Account = { ...alice, id: "7", address: "bob@misskey.example" };
const carol: Account = {
  ...alice,
  id: "8",
  address: "carol@posts.example",
  can: noWriting,
};
const all = [alice, bob, carol];

let root: Root;
let sockets: Socket[];
let asked: { what: string; connection: string | null; body: unknown }[];
let answers: Record<string, () => unknown>;
const leave = vi.fn();

class Socket {
  static readonly OPEN = 1;
  readyState = Socket.OPEN;
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  sent: { timelines: string[] }[] = [];
  isOpen = true;
  constructor(readonly url: URL) {
    sockets.push(this);
  }
  send(text: string) {
    this.sent.push(JSON.parse(text));
  }
  close() {
    this.isOpen = false;
  }
  tell(message: Partial<StreamMessage>) {
    this.onmessage?.({ data: JSON.stringify({ timeline: null, ...message }) });
  }
}
const open = () =>
  sockets
    .filter(({ isOpen }) => isOpen)
    .map(({ url }) => url.searchParams.get("connection"));

const note = (id: string) => noteWith({ id, text: id });
const timeline = (name: "home" | "local", ...ids: string[]): Page => ({
  name: "timeline",
  data: {
    name,
    notes: {
      items: ids.map(note),
      next: null,
      newer: ids[0] ?? null,
      preparing: false,
    },
    first: true,
  } as Extract<Page, { name: "timeline" }>["data"],
});
const viewOf = (page: Page, account: Account | null, user = "alice"): View => ({
  theme: "system",
  user: reader(user),
  page,
  account,
  accounts: all,
});
const column = (
  id: string,
  { id: connection }: Account,
  kind: Column["kind"] = "home",
): Column => ({ id, connection, kind, user: "", share: 12 });
const layoutOf = (...columns: Column[]): ColumnLayout => ({
  version: 1,
  places: columns.map((column) => ({ width: 340, columns: [column] })),
  quiet: [],
});

const pages = "GET /api/v1/pages/a/";
const layoutPath = "/api/v1/me/columns";

async function show(layout: ColumnLayout) {
  root = createRoot(document.body.firstElementChild as Element);
  const view = viewOf({ name: "columns", data: { layout } }, null);
  await act(async () =>
    root.render(<App view={view} leave={leave} counts={false} live />),
  );
  await settle();
}
const settle = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(2 * times.request);
  });
const at = (id: string) =>
  document.querySelector(`[data-column="${id}"]`) as HTMLElement;
const notesIn = (id: string) =>
  [...at(id).querySelectorAll("[data-anchor]")].map((element) =>
    element.getAttribute("data-anchor"),
  );
const button = (id: string, name: string) => {
  const found = [
    ...at(id).querySelectorAll<HTMLElement>("button, a, input"),
  ].find((element) =>
    (element.getAttribute("aria-label") ?? element.textContent ?? "").includes(
      name,
    ),
  );
  if (found === undefined) throw new Error(`no "${name}" in ${id}`);
  return found;
};
async function click(element: HTMLElement) {
  await act(async () => element.click());
  await settle();
}
const stored = () =>
  asked.filter(({ what }) => what === `PUT ${layoutPath}`).at(-1)
    ?.body as ColumnLayout;
const pagesAsked = () =>
  asked.map(({ what }) => what).filter((what) => what.startsWith(pages));
const order = () =>
  [...document.querySelectorAll<HTMLElement>("[data-column]")].map(
    ({ dataset }) => dataset.column,
  );

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("WebSocket", Socket);
  vi.stubGlobal("CSS", { escape: (value: string) => value });
  vi.stubGlobal(
    "confirm",
    vi.fn(() => true),
  );
  // Every column is on the screen as soon as somebody looks.
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(
        private tell: (
          entries: { target: Element; isIntersecting: boolean }[],
        ) => void,
      ) {}
      observe(target: Element) {
        if (target.matches("[data-column]")) {
          this.tell([{ target, isIntersecting: true }]);
        }
      }
      unobserve() {}
      disconnect() {}
    },
  );
  Element.prototype.scrollIntoView = vi.fn();
  Element.prototype.scrollTo = vi.fn() as never;
  Element.prototype.scrollBy = vi.fn() as never;
  vi.stubGlobal("fetch", async (url: string, init: RequestInit = {}) => {
    const what = `${init.method ?? "GET"} ${url}`;
    asked.push({
      what,
      connection: new Headers(init.headers).get("Mikao-Connection"),
      body: init.body && JSON.parse(String(init.body)),
    });
    const gone = new Promise((_, reject) =>
      init.signal?.addEventListener("abort", () => reject(new Error("gone"))),
    );
    gone.catch(() => {});
    const answer = await Promise.race([answers[what]?.(), gone]);
    if (answer === undefined) throw new Error(`unexpected: ${what}`);
    return answer instanceof Response ? answer : Response.json(answer);
  });
  history.replaceState(null, "", "/columns");
  document.body.innerHTML = '<div id="root"></div>';
  localStorage.clear();
  leave.mockClear();
  sockets = [];
  asked = [];
  answers = {
    [`${pages}${alice.address}/home`]: () =>
      viewOf(timeline("home", "n2", "n1"), alice),
    [`${pages}${alice.address}/local`]: () =>
      viewOf(timeline("local", "n2"), alice),
    [`${pages}${bob.address}/home`]: () => viewOf(timeline("home", "n2"), bob),
    [`${pages}${carol.address}/home`]: () =>
      viewOf(timeline("home", "9"), carol),
  };
});
afterEach(async () => {
  await act(async () => root.unmount());
  expect(open()).toEqual([]);
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test("each column has the page, the address and the stream of its account", async () => {
  await show(
    layoutOf(
      column("a", alice),
      column("b", alice, "local"),
      column("c", bob),
      column("d", carol),
    ),
  );
  expect(notesIn("a")).toEqual(["n2", "n1"]);
  expect(notesIn("c")).toEqual(["n2"]);
  for (const [id, account] of Object.entries({ a: alice, c: bob, d: carol })) {
    expect(at(id).querySelector(".address")?.textContent).toBe(account.address);
  }
  expect(at("a").className).toContain("hue-0");
  expect(at("c").className).toContain("hue-1");
  // One stream for both columns of alice, and none for a Mastodon account.
  expect(open()).toEqual(["1", "7"]);
  await act(async () => sockets[0]?.onopen?.());
  expect(sockets[0]?.sent[0]?.timelines.sort()).toEqual(["home", "local"]);
  await click(button("d", "Look for posts"));
  expect(pagesAsked().at(-1)).toBe(`${pages}${carol.address}/home`);
});

test("what one does in a column is done with its account", async () => {
  await show(layoutOf(column("a", alice), column("c", bob)));
  // The same note is in both columns.
  const reply = `/api/v1/accounts/${bob.address}/composer?reply=n2`;
  answers[`GET ${reply}`] = () => new Promise(() => {});
  await click(button("c", "Reply"));
  expect(asked.at(-1)).toMatchObject({
    what: `GET ${reply}`,
    connection: "7",
  });
  expect(at("a").textContent).not.toContain("Loading...");
});

test("links of the account open in the column, others as pages", async () => {
  await show(layoutOf(column("a", alice), column("c", bob)));
  const thread = `/a/${bob.address}/notes/n2`;
  const page: Page = { name: "not-found", data: {} };
  answers[`GET /api/v1/pages${thread}`] = () => viewOf(page, bob);
  const inColumn = at("c").querySelector<HTMLAnchorElement>(
    `a[href="${thread}"]`,
  );
  await click(inColumn as HTMLElement);
  expect(location.pathname).toBe("/columns");
  expect(at("c").textContent).toContain("Page not found");
  expect(notesIn("a")).toEqual(["n2", "n1"]);

  // The other column goes on, too. Each goes back by itself.
  const other = `/a/${alice.address}/notes/n1`;
  answers[`GET /api/v1/pages${other}`] = () => viewOf(page, alice);
  await click(at("a").querySelector(`a[href="${other}"]`) as HTMLElement);
  answers[`GET /api/v1/accounts/${bob.address}`] = () => ({
    id: "7",
    state: "active",
  });
  await click(button("c", "Back in this column"));
  expect(notesIn("c")).toEqual(["n2"]);
  expect(at("a").textContent).toContain("Page not found");
  expect(history.state.columns).toEqual({ a: [other], c: [] });
});

test("a column scrolls itself, also while all columns are rendered", async () => {
  const scrollDocument = vi.fn();
  vi.stubGlobal("scrollTo", scrollDocument);
  vi.stubGlobal("scrollBy", scrollDocument);
  await show(layoutOf(column("a", alice)));
  const thread = `/a/${alice.address}/notes/n1`;
  answers[`GET /api/v1/pages${thread}`] = () =>
    viewOf({ name: "not-found", data: {} }, alice);
  answers[`GET /api/v1/accounts/${alice.address}`] = () => ({
    id: "1",
    state: "active",
  });
  await click(at("a").querySelector(`a[href="${thread}"]`) as HTMLElement);
  await act(async () => sockets[0]?.onopen?.());
  // The number is in the heads, so both happen at once.
  await act(async () => {
    button("a", "Back in this column").click();
    await vi.advanceTimersByTimeAsync(0);
    sockets[0]?.tell({ type: "unread", unread: 3, followRequests: false });
    await vi.advanceTimersByTimeAsync(times.request);
  });
  expect(notesIn("a")).toEqual(["n2", "n1"]);
  expect(scrollDocument).not.toHaveBeenCalled();
});

test("going back in the browser undoes the last step in any column", async () => {
  await show(layoutOf(column("a", alice)));
  const thread = `/a/${alice.address}/notes/n1`;
  answers[`GET /api/v1/pages${thread}`] = () =>
    viewOf({ name: "not-found", data: {} }, alice);
  answers[`GET /api/v1/accounts/${alice.address}`] = () => ({
    id: "1",
    state: "active",
  });
  await click(at("a").querySelector(`a[href="${thread}"]`) as HTMLElement);
  await act(async () => {
    const popped = new Promise((done) =>
      addEventListener("popstate", done, { once: true }),
    );
    history.back();
    await vi.advanceTimersByTimeAsync(50);
    await popped;
  });
  await settle();
  expect(notesIn("a")).toEqual(["n2", "n1"]);
  expect(asked.map(({ what }) => what)).not.toContain(
    "GET /api/v1/pages/columns",
  );
});

test("a page with another address is shown in the column", async () => {
  const [wrong, right] = ["Bob", "bob"].map(
    (name) => `/a/${alice.address}/users/${name}`,
  ) as [string, string];
  answers[`GET /api/v1/pages${wrong}`] = () =>
    Response.json(
      { error: { code: "load_document", message: "", to: right } },
      { status: 409 },
    );
  answers[`GET /api/v1/pages${right}`] = () =>
    viewOf({ name: "not-found", data: {} }, alice);
  answers[`PUT ${layoutPath}`] = () => ({ ...stored(), version: 2 });
  await show(
    layoutOf({ ...column("a", alice), kind: "user", user: "Bob" } as Column),
  );
  expect(at("a").textContent).toContain("Page not found");
  expect(leave).not.toHaveBeenCalled();
  // It is what the column is for, so there is nothing to go back to.
  expect(() => button("a", "Back in this column")).toThrow();
  expect(stored().places[0]?.columns[0]?.user).toBe("bob");
});

test.each([
  ["another user", () => viewOf(timeline("home", "x1"), alice, "mallory")],
  [
    "another connection",
    () => viewOf(timeline("home", "x1"), { ...alice, id: "99" }),
  ],
  ["nobody", () => Response.json({ error: {} }, { status: 401 })],
])("nothing shows of %s", async (_, answer) => {
  answers[`${pages}${alice.address}/home`] = answer;
  await show(layoutOf(column("a", alice)));
  expect(notesIn("a")).toEqual([]);
  expect(leave).toHaveBeenCalledWith(location.href);
});

test("a failure of mikao does not count as somebody else", async () => {
  answers[`${pages}${alice.address}/home`] = () =>
    Response.json(
      { ...viewOf({ name: "server-error", data: {} }, null), user: null },
      { status: 500 },
    );
  await show(layoutOf(column("a", alice), column("c", bob)));
  expect(at("a").textContent).toContain("This could not be loaded.");
  expect(notesIn("c")).toEqual(["n2"]);
  expect(leave).not.toHaveBeenCalled();
});

test("one server that is down does not concern other columns", async () => {
  answers[`${pages}${alice.address}/home`] = () => {
    throw new TypeError("no network");
  };
  await show(layoutOf(column("a", alice), column("c", bob)));
  expect(at("a").textContent).toContain("This could not be loaded.");
  expect(notesIn("c")).toEqual(["n2"]);
  answers[`${pages}${alice.address}/home`] = () =>
    viewOf(timeline("home", "n3"), alice);
  await click(button("a", "Try again"));
  expect(notesIn("a")).toEqual(["n3"]);
});

test("a server that does not answer holds up its own account only", async () => {
  const hang = () => new Promise(() => {});
  answers[`${pages}${alice.address}/home`] = hang;
  answers[`${pages}${alice.address}/local`] = hang;
  await show(
    layoutOf(
      column("a", alice),
      column("b", alice, "local"),
      column("e", alice),
      column("f", alice),
      column("c", bob),
      column("d", carol),
    ),
  );
  expect(notesIn("c")).toEqual(["n2"]);
  expect(notesIn("d")).toEqual(["9"]);
  expect(
    pagesAsked().filter((what) => what.includes(alice.address)),
  ).toHaveLength(2);
});

test("a quiet timeline does not wait for a stream", async () => {
  await show({ ...layoutOf(column("a", alice)), quiet: ["1"] });
  expect(open()).toEqual([]);
  const before = at("a").textContent;
  expect(before).not.toContain("Show newer notes");
  await act(async () => {
    await vi.advanceTimersByTimeAsync(20_000);
  });
  // Nothing comes to stand above what one reads.
  expect(at("a").textContent).toBe(before);
});

test("an account can be kept from being live", async () => {
  answers[`PUT ${layoutPath}`] = () => ({
    ...layoutOf(column("a", alice), column("c", bob)),
    version: 2,
    quiet: ["7"],
  });
  await show(layoutOf(column("a", alice), column("c", bob)));
  expect(open()).toEqual(["1", "7"]);
  await click(at("c").querySelector("input[type=checkbox]") as HTMLElement);
  expect(open()).toEqual(["1"]);
  expect(asked.at(-1)?.body).toMatchObject({ version: 1, quiet: ["7"] });
});

/** Something that mikao answers only when it is told to. */
function later(value: unknown) {
  let give = () => {};
  const answer = new Promise((done) => {
    give = () => done(value);
  });
  return {
    answer: () => answer,
    async give() {
      give();
      await settle();
    },
  };
}
const thread = `/a/${alice.address}/notes/n1`;
async function openThread(id: string) {
  answers[`GET /api/v1/pages${thread}`] = () =>
    viewOf({ name: "not-found", data: {} }, alice);
  await click(at(id).querySelector(`a[href="${thread}"]`) as HTMLElement);
  expect(notesIn(id)).toEqual([]);
}
const usable = `GET /api/v1/accounts/${alice.address}`;
const home = `${pages}${alice.address}/home`;

test("a page that a column has shown shows at once, and catches up", async () => {
  await show(layoutOf(column("a", alice), column("b", alice, "local")));
  await openThread("a");
  answers[usable] = () => ({ id: "1", state: "active" });
  const now = later(viewOf(timeline("home", "n3", "n2", "n1"), alice));
  answers[home] = now.answer;
  await click(button("a", "Back in this column"));
  expect(notesIn("a")).toEqual(["n2", "n1"]);

  // Another column of the account finds it, too, and goes on by itself.
  await openThread("a");
  await click(
    at("b").querySelector(`a[href="/a/${alice.address}/home"]`) as HTMLElement,
  );
  expect(notesIn("b")).toEqual(["n2", "n1"]);
  await now.give();
  expect(notesIn("b")).toEqual(["n3", "n2", "n1"]);
});

test("a page that opens from a column goes on with what that has", async () => {
  await show(layoutOf(column("a", alice)));
  answers[usable] = () => ({ id: "1", state: "active" });
  answers[home] = later(null).answer;
  await click(button("a", "Open as a page"));
  expect(location.pathname).toBe(`/a/${alice.address}/home`);
  expect(document.querySelector("[data-column]")).toBeNull();
  expect(document.querySelectorAll("main [data-anchor]")).toHaveLength(2);
});

test("without a proof of the session, a column asks mikao first", async () => {
  await show({ ...layoutOf(column("a", alice)), quiet: ["1"] });
  await openThread("a");
  await act(async () => {
    await vi.advanceTimersByTimeAsync(limits.proof);
  });
  const allowed = later({ id: "1", state: "active" });
  answers[usable] = allowed.answer;
  answers[home] = later(null).answer;
  await click(button("a", "Back in this column"));
  expect(notesIn("a")).toEqual([]);
  await allowed.give();
  expect(notesIn("a")).toEqual(["n2", "n1"]);
});

test("a kept page goes at once if the session has ended", async () => {
  await show(layoutOf(column("a", alice), column("c", bob)));
  await openThread("a");
  answers[usable] = () => Response.json({ error: {} }, { status: 401 });
  answers[home] = later(null).answer;
  await click(button("a", "Back in this column"));
  expect(notesIn("a")).toEqual([]);
  // What others show belongs to the same reader.
  expect(notesIn("c")).toEqual([]);
  expect(leave).toHaveBeenCalledWith(location.href);
});

test("after a logout in another tab, no column shows anything", async () => {
  await show(layoutOf(column("a", alice), column("c", bob)));
  await openThread("a");
  const back = later(viewOf(timeline("home", "n2", "n1"), alice));
  answers[home] = back.answer;
  answers[usable] = later(null).answer;
  await click(button("a", "Back in this column"));
  expect(notesIn("a")).toEqual(["n2", "n1"]);
  await act(async () => {
    localStorage.removeItem("mikao:reader");
    dispatchEvent(new StorageEvent("storage", { key: "mikao:reader" }));
  });
  await back.give();
  for (const id of ["a", "c"]) {
    expect(notesIn(id)).toEqual([]);
    expect(at(id).textContent).toContain("You have been logged out");
  }
  expect(leave).not.toHaveBeenCalled();
  await click(button("a", "Load again"));
  expect(notesIn("a")).toEqual([]);
  expect(leave).toHaveBeenCalledWith(location.href);
});

/** Begins a reply in a column. */
async function writeIn(id: string, account: Account, text: string) {
  const composer = {
    ...composerLimits,
    textLimit: 3000,
    fileLimit: 1 << 20,
    target: {
      quote: false,
      note: note("n2"),
      visibilities: ["public"],
      recipients: [],
    },
  };
  answers[`GET /api/v1/accounts/${account.address}/composer?reply=n2`] = () =>
    composer;
  await click(button(id, "Reply"));
  const field = at(id).querySelector("textarea") as HTMLTextAreaElement;
  await act(async () => {
    Object.getOwnPropertyDescriptor(
      HTMLTextAreaElement.prototype,
      "value",
    )?.set?.call(field, text);
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settle();
  return () => at(id).querySelector("textarea")?.value;
}

test("a column with unsent text keeps it after a logout", async () => {
  await show(layoutOf(column("a", alice), column("c", bob)));
  const text = await writeIn("c", bob, "Half a sentence");
  await act(async () => {
    localStorage.removeItem("mikao:reader");
    dispatchEvent(new StorageEvent("storage", { key: "mikao:reader" }));
  });
  expect(notesIn("a")).toEqual([]);
  expect(text()).toBe("Half a sentence");
  // Also if mikao then says so to the column itself.
  answers[`${pages}${bob.address}/home`] = () =>
    Response.json({ error: {} }, { status: 401 });
  await click(button("c", "Look for notes"));
  expect(text()).toBe("Half a sentence");
  expect(leave).toHaveBeenCalledWith(location.href);
});

test("a click on what still shows while another page loads leads there", async () => {
  await show(layoutOf(column("a", alice)));
  answers[`GET /api/v1/pages${thread}`] = later(null).answer;
  await click(at("a").querySelector(`a[href="${thread}"]`) as HTMLElement);
  // The column is on its way to the thread, so this is a further step.
  const before = pagesAsked().length;
  answers[home] = later(null).answer;
  await click(
    at("a").querySelector(
      `.tabs a[href="/a/${alice.address}/home"]`,
    ) as HTMLElement,
  );
  expect(history.state.columns.a).toHaveLength(2);
  expect(pagesAsked().length).toBeGreaterThan(before);
  expect(notesIn("a")).toEqual(["n2", "n1"]);
});

test("moving a column keeps what it shows", async () => {
  answers[`PUT ${layoutPath}`] = () => ({
    ...layoutOf(column("c", bob), column("a", alice)),
    version: 2,
  });
  await show(layoutOf(column("a", alice), column("c", bob)));
  const shown = at("a").querySelector("[data-anchor]");
  const before = pagesAsked().length;
  await click(button("a", "Move right"));
  expect(order()).toEqual(["c", "a"]);
  expect(at("a").querySelector("[data-anchor]")).toBe(shown);
  expect(pagesAsked()).toHaveLength(before);
  expect(open()).toEqual(["1", "7"]);
});

test("a change is made again to what another tab has stored", async () => {
  const theirs = {
    ...layoutOf(column("c", bob), column("a", alice), column("d", carol)),
    version: 5,
  };
  let refusals = 1;
  answers[`PUT ${layoutPath}`] = () =>
    refusals-- > 0
      ? Response.json(
          { error: { code: "columns_changed", message: "" } },
          { status: 409 },
        )
      : { ...(asked.at(-1)?.body as ColumnLayout), version: 6 };
  answers[`GET ${layoutPath}`] = () => theirs;
  await show(layoutOf(column("a", alice), column("c", bob)));
  const confirmed = button("c", "Remove the column");
  await click(confirmed);
  expect(order()).toEqual(["a", "d"]);
  expect(stored()).toMatchObject({ version: 5 });
});

test("what could not be stored can be tried again or undone", async () => {
  answers[`PUT ${layoutPath}`] = () =>
    Response.json(
      { error: { code: "internal", message: "Something went wrong." } },
      { status: 500 },
    );
  await show(layoutOf(column("a", alice), column("c", bob)));
  await click(button("a", "Move right"));
  expect(order()).toEqual(["c", "a"]);
  expect(document.body.textContent).toContain("could not be stored");
  const undo = [...document.querySelectorAll("button")].find(
    ({ textContent }) => textContent === "Undo",
  );
  await click(undo as HTMLElement);
  expect(order()).toEqual(["a", "c"]);
  expect(document.body.textContent).not.toContain("could not be stored");
});

test("the keyboard moves and resizes", async () => {
  let version = 1;
  answers[`PUT ${layoutPath}`] = () => ({
    ...(asked.at(-1)?.body as ColumnLayout),
    version: ++version,
  });
  await show(layoutOf(column("a", alice), column("c", bob)));
  const press = async (element: Element, key: string) => {
    await act(async () =>
      element.dispatchEvent(
        new KeyboardEvent("keydown", { key, bubbles: true }),
      ),
    );
    await settle();
  };
  await press(button("a", "Move the column"), "ArrowRight");
  expect(order()).toEqual(["c", "a"]);
  expect(at("a").contains(document.activeElement)).toBe(true);
  const divider = document.querySelector("[role=separator]") as HTMLElement;
  expect(divider.getAttribute("aria-valuenow")).toBe("340");
  await press(divider, "ArrowRight");
  expect(divider.getAttribute("aria-valuenow")).toBe("360");
  expect(document.querySelector(".place")?.className).toContain("w-360");
  expect(stored().places[0]?.width).toBe(360);
});
