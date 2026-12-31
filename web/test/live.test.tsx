// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { App } from "../src/App";
import { closed, times } from "../src/live/stream";
import { pace } from "../src/live/useNewest";
import type {
  Account,
  Note,
  NotePage,
  Notification,
  Page,
  StreamMessage,
  View,
} from "../src/pagedata.gen";
import { accounts, connection, reader } from "./pages";

const alice = accounts[0] as Account;
const other: Account = { ...alice, id: "7", address: "carol@other.example" };
const base = "/a/alice@misskey.example";
const api = "/api/v1/accounts/alice@misskey.example";
const home = `${api}/timelines/home`;

/** The WebSockets that were opened. */
let sockets: Socket[];

class Socket {
  static readonly OPEN = 1;
  readyState = Socket.OPEN;
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: string }) => void) | null = null;
  onclose: ((event: { code: number }) => void) | null = null;
  sent: { timelines: string[]; watch: string[]; unwatch: string[] }[] = [];
  isOpen = true;
  constructor(readonly url: URL) {
    sockets.push(this);
  }
  send(text: string) {
    if (this.readyState !== Socket.OPEN) throw new Error("it is closing");
    this.sent.push(JSON.parse(text));
  }
  close() {
    this.isOpen = false;
  }
  tell(message: Partial<StreamMessage>) {
    this.onmessage?.({ data: JSON.stringify({ timeline: null, ...message }) });
  }
}

const last = () => sockets.at(-1) as Socket;
const open = () => sockets.filter(({ isOpen }) => isOpen);

const viewOf = (page: Page, account = alice): View => ({
  theme: "system",
  user: reader("alice"),
  page,
  account,
  accounts: [alice, other],
});
const note = (id: string, more: Partial<Note> = {}) =>
  noteWith({ id, text: `text ${id}`, ...more });
const pageOf = (ids: string[], next: string | null = null): NotePage => ({
  items: ids.map((id) => note(id)),
  next,
  newer: ids[0] ?? null,
});
const timeline = (ids: string[], first = true) =>
  viewOf({
    name: "timeline",
    data: { name: "home", notes: pageOf(ids), first },
  });
const item = (id: string): Notification => ({
  id,
  createdAt: "2026-12-28T08:00:00Z",
  type: "app",
  misskeyType: "app",
  by: [],
  note: null,
  subject: "",
  text: `text ${id}`,
});
const notifications = (ids: string[]) => ({
  items: ids.map(item),
  next: null,
  newest: ids[0] ?? null,
  unread: 0,
  followRequests: false,
});

let root: Root;
let hidden: boolean;
let scrolled: number;
let answers: Record<string, unknown[]>;
let asked: string[];

async function show(view: View, counts = false) {
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () =>
    root.render(<App view={view} leave={() => {}} counts={counts} live />),
  );
}
const wait = (time: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(time);
  });

/** Opens the last socket and says that everything is live. */
async function begin(name: "home" | null = "home") {
  await act(async () => last().onopen?.());
  await act(async () => last().tell({ type: "live" }));
  if (name !== null) {
    await act(async () => last().tell({ type: "live", timeline: name }));
  }
  await wait(2 * pace.settle);
}
const arrive = async (...ids: string[]) => {
  await act(async () => {
    for (const id of ids) {
      last().tell({ type: "note", timeline: "home", note: note(id) });
    }
  });
  await wait(pace.together);
};
const end = (code = 1006) => act(async () => last().onclose?.({ code }));
const setHidden = (now: boolean) =>
  act(async () => {
    hidden = now;
    document.dispatchEvent(new Event("visibilitychange"));
  });

const shown = () =>
  [...document.querySelectorAll(".notes > [data-anchor]")].map((element) =>
    element.getAttribute("data-anchor"),
  );
const text = () => document.querySelector("main")?.textContent ?? "";
const click = (label: string) =>
  act(async () => {
    const found = [...document.querySelectorAll<HTMLElement>("a, button")].find(
      ({ textContent }) => textContent === label,
    );
    if (found === undefined) throw new Error(`no "${label}"`);
    found.click();
  });

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("WebSocket", Socket);
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("scrollBy", vi.fn());
  vi.stubGlobal("CSS", { escape: (value: string) => value });
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      observe() {}
      disconnect() {}
    },
  );
  vi.stubGlobal("fetch", async (url: string) => {
    asked.push(url);
    const answer = answers[url]?.shift();
    if (answer === undefined) throw new Error(`unexpected: ${url}`);
    return answer instanceof Response ? answer : Response.json(answer);
  });
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
  history.replaceState(null, "", `${base}/home`);
  document.body.innerHTML = '<div id="root"></div>';
  localStorage.clear();
  sockets = [];
  asked = [];
  answers = {};
  hidden = false;
  scrolled = 0;
  vi.spyOn(window, "scrollY", "get").mockImplementation(() => scrolled);
});

afterEach(async () => {
  await act(async () => root.unmount());
  expect(open()).toEqual([]);
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test("new notes appear above, once and in order", async () => {
  answers[`${home}?since=n5`] = [pageOf(["n7", "n6"])];
  answers[`${home}?since=n7`] = [pageOf([])];
  await show(timeline(["n5", "n4"]));
  expect(last().url.href).toBe(
    `ws://${location.host}${api}/stream?connection=${alice.id}`,
  );
  await act(async () => last().onopen?.());
  expect(last().sent).toEqual([
    { timelines: ["home"], watch: ["n5", "n4"], unwatch: [] },
  ]);
  // They arrive before what lies between is loaded.
  await act(async () => last().tell({ type: "live", timeline: "home" }));
  await arrive("n8");
  expect(shown()).toEqual(["n5", "n4"]);
  await wait(2 * pace.settle);
  expect(shown()).toEqual(["n8", "n7", "n6", "n5", "n4"]);
  expect(text()).toContain("New notes appear by themselves.");
  await arrive("n9", "n9", "n8", "n5a");
  expect(shown()).toEqual(["n9", "n8", "n7", "n6", "n5a", "n5", "n4"]);
  expect(asked).toHaveLength(2);
  // Whoever is at the top sees them, so there is nothing to lead to.
  expect(document.querySelector(".new-above")).toBeNull();
  // It asks for changes of the new ones too.
  await wait(times.request);
  expect(
    last()
      .sent.flatMap(({ watch }) => watch)
      .sort(),
  ).toEqual(shown().sort());
});

test("further down, a button tells how many are above", async () => {
  answers[`${home}?since=n5`] = [pageOf(["n7", "n6"])];
  answers[`${home}?since=n7`] = [pageOf([])];
  await show(timeline(["n5", "n4"]));
  await begin();
  expect(document.querySelector(".new-above")).toBeNull();
  scrolled = 500;
  await arrive("n8", "n9");
  expect(document.querySelector(".new-above")?.textContent).toBe(
    "2 new notes above",
  );
});

test("a dialog or a video at the top holds the page still", async () => {
  answers[`${home}?since=n5`] = [pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  const button = () => document.querySelector(".new-above")?.textContent;
  const dialog = document.createElement("dialog");
  dialog.open = true;
  document.body.append(dialog);
  await arrive("n6");
  expect(button()).toBe("1 new note above");
  dialog.remove();
  const video = document.createElement("video");
  Object.defineProperty(video, "paused", { value: false });
  document.body.append(video);
  await arrive("n7");
  expect(button()).toBe("2 new notes above");
  video.remove();
  await arrive("n8");
  expect(button()).toBe("2 new notes above");
});

test("what is loaded may overlap with what has arrived", async () => {
  answers[`${home}?since=n5`] = [pageOf(["n7", "n6"])];
  await show(timeline(["n5"]));
  await act(async () => last().onopen?.());
  await act(async () => last().tell({ type: "live", timeline: "home" }));
  await arrive("n7", "n8");
  await wait(2 * pace.settle);
  expect(shown()).toEqual(["n8", "n7", "n6", "n5"]);
  expect(asked).toHaveLength(1);
});

test("an empty timeline gets its first note", async () => {
  answers[home] = [pageOf([])];
  await show(timeline([]));
  await begin();
  await arrive("n1");
  expect(shown()).toEqual(["n1"]);
});

test("after a gap, what was missed comes first", async () => {
  answers[`${home}?since=n5`] = [pageOf([]), pageOf(["n6"])];
  answers[`${home}?since=n6`] = [pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  await end();
  expect(text()).not.toContain("by themselves");
  await wait(times.retry);
  expect(sockets).toHaveLength(2);
  await act(async () => last().onopen?.());
  expect(last().sent[0]).toEqual({
    timelines: ["home"],
    watch: ["n5"],
    unwatch: [],
  });
  await act(async () => last().tell({ type: "live", timeline: "home" }));
  await arrive("n7");
  await wait(2 * pace.settle);
  expect(shown()).toEqual(["n7", "n6", "n5"]);
  // The connection between mikao and the server is another one.
  answers[`${home}?since=n7`] = [pageOf(["n8"])];
  answers[`${home}?since=n8`] = [pageOf([])];
  await act(async () => last().tell({ type: "down" }));
  expect(text()).not.toContain("by themselves");
  await act(async () => last().tell({ type: "live", timeline: "home" }));
  await wait(2 * pace.settle);
  expect(shown()).toEqual(["n8", "n7", "n6", "n5"]);
});

const offered = () => text().includes("Show newer notes");

test("while the stream is down, the page looks once a minute", async () => {
  answers[`${home}?since=n5`] = [pageOf([]), pageOf(["n6"])];
  answers[`${home}?since=n6`] = [
    pageOf([]),
    Response.json({ error: { code: "busy", message: "No." } }, { status: 503 }),
    pageOf(["n7"]),
  ];
  answers[`${home}?since=n7`] = [pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  // It tells of all that is new.
  for (let i = 0; i < 6; i++) {
    await wait(pace.look / 2);
    await act(async () => last().tell({ type: "alive" }));
  }
  expect(asked).toHaveLength(1);
  await end(closed.unusable);
  await wait(pace.look - pace.step);
  expect(asked).toHaveLength(1);
  await wait(2 * pace.step);
  expect(shown()).toEqual(["n6", "n5"]);
  expect(asked).toHaveLength(3);
  expect(offered()).toBe(false);

  // One can ask once it fails.
  await wait(pace.look);
  expect(offered()).toBe(true);
  await wait(pace.look);
  expect(shown()).toEqual(["n7", "n6", "n5"]);
  expect(offered()).toBe(false);

  // Nobody looks at a tab in the background, but at once when it shows.
  asked = [];
  await setHidden(true);
  await wait(10 * pace.look);
  expect(asked).toEqual([]);
  answers[`${home}?since=n7`] = [pageOf([])];
  await setHidden(false);
  await wait(pace.patience + pace.step);
  expect(asked).toHaveLength(1);
});

test("a tab that shows again leaves it to the stream to catch up", async () => {
  answers[`${home}?since=n5`] = [pageOf([]), pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  await setHidden(true);
  await wait(times.hidden + 5 * pace.look);
  await setHidden(false);
  await wait(pace.patience / 2);
  await begin();
  await wait(pace.look);
  expect(asked).toHaveLength(2);
});

test("an account without a stream is asked once a minute", async () => {
  const quiet = { ...alice, can: { ...alice.can, live: false } };
  const view = timeline(["n5"]);
  answers[`${home}?since=n5`] = [pageOf(["n7", "n6"])];
  answers[`${home}?since=n7`] = [pageOf([])];
  await show({ ...view, account: quiet, accounts: [quiet, other] });
  expect(offered()).toBe(false);
  await wait(pace.look - 1);
  expect(asked).toEqual([]);
  await wait(1);
  expect(shown()).toEqual(["n7", "n6", "n5"]);
  expect(asked).toHaveLength(2);
  expect(sockets).toEqual([]);
});

test("a gap that is too large is not hidden", async () => {
  answers[`${home}?since=n10`] = [pageOf(["n11"])];
  answers[`${home}?since=n11`] = [pageOf(["n12"])];
  answers[`${home}?since=n12`] = [pageOf(["n13"])];
  await show(timeline(["n10"]));
  scrolled = 500;
  await begin();
  expect(shown()).toEqual(["n13", "n12", "n11", "n10"]);
  expect(text()).toContain("There are more new notes");
  await arrive("n99");
  expect(shown()).not.toContain("n99");
  // The reader asks for the rest.
  answers[`${home}?since=n13`] = [pageOf(["n14"])];
  answers[`${home}?since=n14`] = [pageOf([])];
  await click("Show newer notes");
  await wait(2 * pace.settle);
  await arrive("n15");
  expect(shown().slice(0, 3)).toEqual(["n15", "n14", "n13"]);
  expect(text()).not.toContain("There are more new notes");
});

test("a gap that is too large does not stop whoever is at the top", async () => {
  answers[`${home}?since=n10`] = [pageOf(["n11"])];
  answers[`${home}?since=n11`] = [pageOf(["n12"])];
  answers[`${home}?since=n12`] = [pageOf(["n13"])];
  answers[`/api/v1/pages${base}/home`] = [timeline(["n98", "n97"])];
  answers[`${home}?since=n98`] = [pageOf([])];
  await show(timeline(["n10"]));
  await begin();
  await wait(2 * pace.settle);
  expect(shown()).toEqual(["n98", "n97"]);
  await arrive("n99");
  expect(shown()).toEqual(["n99", "n98", "n97"]);
  expect(text()).not.toContain("There are more new notes");
});

test("a failure to load what was missed is repaired later", async () => {
  answers[`${home}?since=n5`] = [
    Response.json(
      { error: { code: "server_unavailable", message: "No." } },
      { status: 502 },
    ),
    pageOf([]),
  ];
  await show(timeline(["n5"]));
  await begin();
  await arrive("n6");
  expect(shown()).toEqual(["n5"]);
  await wait(2 * pace.retry);
  expect(shown()).toEqual(["n6", "n5"]);
});

test("a full list drops only what is not on the screen", async () => {
  const ids = Array.from({ length: 200 }, (_, i) => `n${900 - i}`);
  answers[`${home}?since=n900`] = [pageOf([])];
  await show(timeline(ids));
  scrolled = 500;
  await begin();
  const place = vi.spyOn(Element.prototype, "getBoundingClientRect");
  place.mockReturnValue({ top: 5_000, bottom: 5_100 } as DOMRect);
  await arrive("n901");
  expect(shown()).toHaveLength(200);
  expect(shown()[0]).toBe("n901");
  place.mockReturnValue({ top: 100, bottom: 200 } as DOMRect);
  await arrive("n902");
  expect(shown()[0]).toBe("n901");
  expect(text()).toContain("There are more new notes");
});

test("other parts of a timeline get no new notes", async () => {
  await show(timeline(["n5"], false));
  await act(async () => last().onopen?.());
  expect(last().sent[0]?.timelines).toEqual([]);
});

test("a page that one comes back to goes on getting new notes", async () => {
  answers[`${home}?since=n5`] = [pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  const local = viewOf({
    name: "timeline",
    data: { name: "local", notes: pageOf(["n5"]), first: true },
  });
  answers[`/api/v1/pages${base}/local`] = [local];
  await click("Local");
  await wait(times.request);
  // The same socket goes on.
  expect(sockets).toHaveLength(1);
  expect(last().sent.at(-1)).toMatchObject({ timelines: ["local"] });
  answers[api] = [{ ...connection, id: alice.id, state: "active" }];
  answers[`/api/v1/pages${base}/home`] = [timeline(["n6", "n5"])];
  answers[`${home}?since=n6`] = [pageOf(["n7"])];
  answers[`${home}?since=n7`] = [pageOf([])];
  await act(async () => {
    const popped = new Promise((done) =>
      addEventListener("popstate", done, { once: true }),
    );
    history.back();
    await vi.advanceTimersByTimeAsync(50);
    await popped;
  });
  await wait(times.request);
  expect(document.querySelector("h1")?.textContent).toBe("Home");
  expect(shown()).toEqual(["n6", "n5"]);
  expect(last().sent.at(-1)?.timelines).toEqual(["home"]);
  await act(async () => last().tell({ type: "live", timeline: "home" }));
  await wait(2 * pace.settle);
  await arrive("n8");
  expect(shown()).toEqual(["n8", "n7", "n6", "n5"]);
});

test("changes of notes show, but not over one's own", async () => {
  answers[`${home}?since=n5`] = [pageOf([])];
  await show(timeline(["n5", "n4"]));
  await begin();
  const change = (id: string, now: Note | null) =>
    act(async () => last().tell({ type: "changed", noteId: id, note: now }));
  await change("n5", note("n5", { text: "changed" }));
  expect(text()).toContain("changed");
  await change("n4", null);
  expect(text()).toContain("It was deleted.");
  const like = (more: Partial<Note>) =>
    note("n5", { accepts: "likes", ...more });
  await change("n5", like({}));
  const reactions = [
    { reaction: "\u2764", url: "", count: 1, mine: true, usable: true },
  ];
  answers[`${api}/notes/n5/reaction`] = [
    { account: "", note: like({ reactions, text: "liked" }) },
  ];
  await click("Like");
  expect(text()).toContain("liked");
  // That was read before.
  await change("n5", like({ text: "from before" }));
  expect(text()).toContain("liked");
  await wait(2_000);
  await change("n5", like({ reactions, text: "from later" }));
  expect(text()).toContain("from later");
});

test("each account has a stream of its own", async () => {
  answers[`${home}?since=n5`] = [pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  const theirs = {
    ...timeline(["x1"]),
    account: other,
  };
  answers[`/api/v1/pages/a/${other.address}/home`] = [theirs];
  await act(async () =>
    document
      .querySelector<HTMLElement>(`a[href="/a/${other.address}/home"]`)
      ?.click(),
  );
  expect(sockets).toHaveLength(2);
  expect(sockets[0]?.isOpen).toBe(false);
  expect(last().url.href).toContain(`/${other.address}/stream?connection=7`);
  // What was still on its way for the other one changes nothing.
  await act(async () =>
    sockets[0]?.tell({ type: "note", timeline: "home", note: note("n6") }),
  );
  await wait(pace.together);
  expect(shown()).toEqual(["x1"]);
});

test("a tab in the background gives its stream up after a while", async () => {
  answers[`${home}?since=n5`] = [pageOf([]), pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  await setHidden(true);
  await wait(times.hidden / 2);
  await setHidden(false);
  await wait(times.hidden / 2);
  expect(open()).toHaveLength(1);
  await setHidden(true);
  await act(async () => last().tell({ type: "alive" }));
  await wait(times.hidden);
  expect(open()).toHaveLength(0);
  await wait(times.retryMax);
  expect(sockets).toHaveLength(1);
  await setHidden(false);
  expect(sockets).toHaveLength(2);
  await begin();
  expect(asked).toHaveLength(2);
});

test("it connects again after growing, random pauses", async () => {
  await show(timeline(["n5"]));
  const pauses: number[] = [];
  for (let i = 0; i < 9; i++) {
    const before = sockets.length;
    await end();
    let pause = 0;
    for (; sockets.length === before; pause += 500) await wait(500);
    pauses.push(pause);
  }
  for (const [i, pause] of pauses.entries()) {
    const longest = Math.min(times.retry * 2 ** i, times.retryMax);
    expect(pause).toBeGreaterThanOrEqual(longest / 2);
    expect(pause).toBeLessThanOrEqual(longest + 500);
  }
  // One that has lasted begins anew.
  answers[`${home}?since=n5`] = [pageOf([])];
  await begin();
  for (let i = 0; i < 4; i++) {
    await act(async () => last().tell({ type: "alive" }));
    await wait(times.stable / 3);
  }
  await end();
  await wait(times.retry);
  expect(sockets).toHaveLength(11);
});

test("a connection that has died is noticed", async () => {
  await show(timeline(["n5"]));
  await act(async () => last().onopen?.());
  await wait(times.silence - 1);
  await act(async () => last().tell({ type: "alive" }));
  await wait(times.silence - 1);
  expect(open()).toHaveLength(1);
  await wait(1);
  expect(open()).toHaveLength(0);
  await wait(times.retry);
  expect(open()).toHaveLength(1);
});

test("mikao can say that there is no use in trying again", async () => {
  await show(timeline(["n5"]));
  await act(async () => last().onopen?.());
  await end(closed.unusable);
  await wait(times.retryMax);
  expect(sockets).toHaveLength(1);
});

test("too many streams are tried again much later", async () => {
  await show(timeline(["n5"]));
  await end(closed.tooMany);
  await wait(times.tooMany / 2 - 1);
  expect(sockets).toHaveLength(1);
  await wait(times.tooMany / 2 + 1);
  expect(sockets.length).toBeGreaterThan(1);
});

test("drafts survive a change of the password, but not the logout", async () => {
  const draft = `mikao:${alice.id}:draft`;
  localStorage.setItem("mikao:reader", "alice");
  localStorage.setItem(draft, "x");
  await show(timeline(["n5"]));
  // The browser gets its new session right after this.
  await end(closed.loggedOut);
  await wait(times.retry);
  expect(sockets).toHaveLength(2);
  await act(async () => last().onopen?.());
  await act(async () => last().tell({ type: "live" }));
  expect(localStorage.getItem(draft)).toBe("x");

  await end(closed.loggedOut);
  await wait(times.retry);
  await end(closed.loggedOut);
  expect(localStorage.getItem(draft)).toBe(null);
  await wait(times.retryMax);
  expect(sockets).toHaveLength(3);
});

test("nothing is asked of a socket that is closing", async () => {
  answers[`${home}?since=n5`] = [pageOf([])];
  await show(timeline(["n5"]));
  await begin();
  const socket = last();
  await arrive("n6");
  await wait(times.request);
  const { length } = socket.sent;
  expect(socket.sent.at(-1)?.watch).toEqual(["n6"]);
  socket.readyState = 2;
  await arrive("n7");
  await wait(times.request);
  expect(socket.sent).toHaveLength(length);
});

const counts = "/api/v1/me/unread-notifications";
const unread = (mine: number, theirs: number) => ({
  accounts: [
    {
      id: alice.id,
      account: alice.address,
      unread: mine,
      followRequests: false,
    },
    {
      id: other.id,
      account: other.address,
      unread: theirs,
      followRequests: false,
    },
  ],
});
const mark = () =>
  document.querySelector("nav.navigation .unread")?.textContent ?? "";

test("the stream tells how much is unread, and others are asked for", async () => {
  answers[counts] = [unread(3, 1), unread(3, 2)];
  await show(timeline([], false), true);
  expect(mark()).toBe("3 unread");
  await act(async () => last().onopen?.());
  await act(async () =>
    last().tell({ type: "unread", unread: 4, followRequests: true }),
  );
  expect(mark()).toBe("4 unread");
  expect(text()).not.toContain("Follow requests");
  expect(document.querySelector("nav.navigation")?.textContent).toContain(
    "Follow requests",
  );
  // What mikao has cached is older, and does not count.
  await act(async () => last().tell({ type: "alive" }));
  await wait(65_000 - 1);
  expect(asked.length).toBeGreaterThan(1);
  expect(mark()).toBe("4 unread");
});

test("nobody asks for numbers that the stream tells", async () => {
  answers[counts] = [unread(3, 0), unread(5, 0)];
  const alone = { ...timeline([], false), accounts: [alice] };
  await show(alone, true);
  await act(async () => last().onopen?.());
  await act(async () =>
    last().tell({ type: "unread", unread: 1, followRequests: false }),
  );
  for (let i = 0; i < 6; i++) {
    await act(async () => last().tell({ type: "alive" }));
    await wait(30_000);
  }
  expect(asked).toEqual([counts]);
  // Without it, everything is as before.
  await end();
  expect(asked).toEqual([counts, counts]);
});

test("new notifications appear one by one, and are not doubled", async () => {
  history.replaceState(null, "", `${base}/notifications`);
  const path = `${api}/notifications`;
  answers[`${path}?since=m3`] = [notifications(["m5"])]; // It has m4 inside.
  answers[`${path}?since=m5`] = [notifications([])];
  await show(
    viewOf({
      name: "notifications",
      data: { notifications: notifications(["m3"]), first: true },
    }),
  );
  await act(async () => last().onopen?.());
  await act(async () => last().tell({ type: "live" }));
  const tell = (id: string) =>
    act(async () =>
      last().tell({
        type: "notification",
        notification: { ...item(id), type: "reaction" },
      }),
    );
  await tell("m4");
  await tell("m5");
  await tell("m6");
  await wait(2 * pace.settle);
  expect(shown()).toEqual(["m6", "m5", "m3"]);
  await tell("m7");
  await wait(pace.together);
  expect(shown()).toEqual(["m7", "m6", "m5", "m3"]);
  // They are unread, but nobody has seen them yet.
  expect(asked.filter((url) => url.endsWith("/read"))).toEqual([]);
});
