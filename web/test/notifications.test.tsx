// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import { pace } from "../src/live/useNewest";
import { seenAfter } from "../src/notifications/seen";
import type {
  Account,
  Notification,
  NotificationPage,
  Page,
  ReadMark,
  View,
} from "../src/pagedata.gen";
import { checkConnection } from "./connection";
import { accounts, bobOf, connection, reader } from "./pages";

const alice = accounts[0] as Account;
const base = "/a/alice@misskey.example";
const page = `${base}/notifications`;
const api = "/api/v1/accounts/alice@misskey.example";
const read = `${api}/notifications/read`;
const counts = "/api/v1/me/unread-notifications";

const other: Account = {
  ...alice,
  id: "3",
  address: "carol@other.example",
  displayName: "",
};

const viewOf = (page: Page): View => ({
  theme: "system",
  user: reader("alice"),
  page,
  account: alice,
  accounts: [alice, other],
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
const pageOf = (
  ids: string[],
  { next = null, unread = null }: Partial<NotificationPage> = {},
): NotificationPage => ({
  items: ids.map(item),
  next,
  newest: ids[0] ?? null,
  unread,
  followRequests: unread === null ? null : false,
});
const view = (notifications: NotificationPage, first = true) =>
  viewOf({ name: "notifications", data: { notifications, first } });
const home = viewOf({
  name: "timeline",
  data: {
    name: "home",
    notes: { items: [], next: null, newer: null },
    first: true,
  },
});
const marked = (
  ids: string[] = [],
  answer: Partial<ReadMark> = {},
): ReadMark => ({
  marked: true,
  newer: pageOf(ids),
  unchecked: false,
  ...answer,
});

let root: Root;
const leave = vi.fn();
let answers: Record<string, () => Response>;
/** What was asked, with the bodies. */
let asked: string[];
let hidden: boolean;
/** Says whether the newest notification is on the screen. */
let scroll: (onScreen: boolean) => void;
let onScreen: boolean;

const json =
  (body: unknown, status = 200) =>
  () =>
    Response.json(body, { status });

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("scrollBy", vi.fn());
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    checkConnection(url, init);
    // The page looks for new ones once a minute, which most tests are not about.
    if (url.includes("?since=") && !(url in answers)) {
      return Response.json(pageOf([]));
    }
    asked.push(init?.body ? `${url} ${init.body}` : url);
    const answer = answers[url];
    if (answer === undefined) throw new Error(`unexpected: ${url}`);
    return answer();
  });
  const observers = new Set<() => void>();
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      private tell: () => void;
      constructor(call: (entries: { isIntersecting: boolean }[]) => void) {
        this.tell = () => call([{ isIntersecting: onScreen }]);
      }
      observe() {
        observers.add(this.tell);
        this.tell();
      }
      disconnect() {
        observers.delete(this.tell);
      }
    },
  );
  scroll = (now) => {
    onScreen = now;
    for (const tell of observers) tell();
  };
  onScreen = true;
  hidden = false;
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
  vi.spyOn(document, "visibilityState", "get").mockImplementation(() =>
    hidden ? "hidden" : "visible",
  );
  history.replaceState(null, "", page);
  document.body.innerHTML = '<div id="root"></div>';
  answers = { [read]: json(marked()) };
  asked = [];
  leave.mockClear();
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.useRealTimers();
  vi.restoreAllMocks();
});

async function open(view: View, asksForCounts = false) {
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () =>
    root.render(<App view={view} leave={leave} counts={asksForCounts} />),
  );
}

const wait = (time: number) => act(() => vi.advanceTimersByTimeAsync(time));

async function show(visible: boolean) {
  hidden = !visible;
  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"));
  });
}

const find = (label: string) =>
  [...document.querySelectorAll<HTMLElement>("main a, main button")].find(
    (element) => element.textContent === label,
  );

async function click(label: string) {
  const found = find(label);
  if (found === undefined) throw new Error(`no "${label}"`);
  await act(async () => found.click());
}

const shown = () =>
  [...document.querySelectorAll("[data-anchor]")].map((element) =>
    element.getAttribute("data-anchor"),
  );

const seen = (id: string) => `${read} {"seen":"${id}"}`;

test("notifications are marked once their newest was seen for a while", async () => {
  await open(view(pageOf(["m2", "m1"], { unread: 2 })));
  await wait(seenAfter - 1);
  expect(asked).toEqual([]);
  await wait(1);
  expect(asked).toEqual([seen("m2")]);
  await wait(60_000);
  expect(asked).toHaveLength(1);
});

test.each([
  ["all are read", view(pageOf(["m1"], { unread: 0 }))],
  ["an older part", view(pageOf(["m1"]), false)],
])("nothing is marked if %s is shown", async (_, view) => {
  await open(view);
  await wait(60_000);
  expect(asked).toEqual([]);
});

test("they are marked if the number is unknown, or if none shows", async () => {
  answers[read] = json(marked());
  await open(view(pageOf([], { unread: null })));
  await wait(seenAfter);
  expect(asked).toEqual([seen("")]);
});

test("a tab in the background waits until the reader comes", async () => {
  hidden = true;
  await open(view(pageOf(["m1"], { unread: 1 })));
  await wait(3_600_000);
  expect(asked).toEqual([]);
  // A short look is not enough.
  await show(true);
  await wait(seenAfter / 2);
  await show(false);
  await wait(60_000);
  expect(asked).toEqual([]);
  await show(true);
  await wait(seenAfter);
  expect(asked).toEqual([seen("m1")]);
});

test("without a stream, new ones are looked for, and have to be seen", async () => {
  onScreen = false;
  await open(view(pageOf(["m1"], { unread: 0 })));
  const since = `${api}/notifications?since=m1`;
  answers[since] = json(pageOf(["m2"]));
  await wait(60_000);
  expect(shown()).toEqual(["m2", "m1"]);
  await wait(30_000);
  expect(asked).toEqual([since]);
  await act(async () => scroll(true));
  await wait(seenAfter);
  expect(asked).toEqual([since, seen("m2")]);
});

test("scrolled away from the newest, nothing is marked", async () => {
  onScreen = false;
  await open(view(pageOf(["m1"], { unread: 1 })));
  await wait(60_000);
  expect(asked).toEqual([]);
  scroll(true);
  await wait(seenAfter);
  expect(asked).toEqual([seen("m1")]);
});

test("newer ones show, and have to be seen too", async () => {
  answers[read] = json(marked(["m3", "m2"], { marked: false }));
  await open(view(pageOf(["m1"], { unread: 1 })));
  vi.spyOn(window, "scrollY", "get").mockReturnValue(20);
  await wait(seenAfter - 1);
  onScreen = false; // They go above what one reads.
  await wait(1);
  expect(asked).toEqual([seen("m1")]);
  expect(shown()).toEqual(["m3", "m2", "m1"]);
  expect(document.querySelector("[role=status]")?.textContent).toContain(
    "newer notifications above",
  );
  scroll(false);
  await wait(60_000);
  expect(asked).toHaveLength(1);

  // One arrives while they are marked.
  answers[read] = json(marked(["m4"]));
  scroll(true);
  await wait(seenAfter);
  expect(shown()).toEqual(["m4", "m3", "m2", "m1"]);
  answers[read] = json(marked());
  await wait(seenAfter);
  expect(asked.slice(1)).toEqual([seen("m3"), seen("m4")]);
  await wait(60_000);
  expect(asked).toHaveLength(3);
});

/** Leaves the notifications for the home timeline. */
async function leaveThem() {
  answers[`/api/v1/pages${base}/home`] = json(home);
  await act(async () =>
    document.querySelector<HTMLElement>(`nav a[href="${base}/home"]`)?.click(),
  );
  expect(document.querySelector("h1")?.textContent).toBe("Home");
}

/** Goes there again. The page is told how it is now once the result is called. */
async function comeBack(now: View | null) {
  answers[api] = json({ ...connection, id: alice.id, state: "active" });
  let give = (_: Response) => {};
  const given = new Promise<Response>((done) => {
    give = done;
  });
  answers[`/api/v1/pages${page}`] = () => given as unknown as Response;
  asked = [];
  await act(async () =>
    document
      .querySelector<HTMLElement>(`nav.navigation a[href="${page}"]`)
      ?.click(),
  );
  return () =>
    act(async () =>
      give(now ? Response.json(now) : new Response("{}", { status: 500 })),
    );
}
const markings = () => asked.filter((what) => what.startsWith(read));

test("kept ones show at once, but count as seen only when they are current", async () => {
  await open(view(pageOf(["m1"], { unread: 1 })));
  // It leaves before they count as seen.
  await leaveThem();
  const tellIt = await comeBack(view(pageOf(["m2", "m1"], { unread: 2 })));
  expect(shown()).toEqual(["m1"]);
  // The number is that of the first look, not of this one.
  expect(marks()).toEqual(["1", "1"]);
  await wait(10 * seenAfter);
  expect(markings()).toEqual([]);
  expect(find("Mark as read")).toBeUndefined();

  await tellIt();
  expect(shown()).toEqual(["m2", "m1"]);
  expect(marks()).toEqual(["2", "2"]);
  await wait(seenAfter - 1);
  expect(markings()).toEqual([]);
  await wait(1);
  expect(markings()).toEqual([seen("m2")]);
  expect(marks()).toEqual([]);
});

test("new ones above the screen are not marked", async () => {
  await open(view(pageOf(["m2", "m1"], { unread: 0 })));
  vi.spyOn(window, "scrollY", "get").mockReturnValue(500);
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue(
    new DOMRect(0, 10, 300, 50),
  );
  await leaveThem();
  onScreen = false;
  const tellIt = await comeBack(
    view(pageOf(["m3", "m2", "m1"], { unread: 1 })),
  );
  await tellIt();
  expect(shown()).toEqual(["m3", "m2", "m1"]);
  expect(document.querySelector(".new-above")?.textContent).toBe(
    "1 new notification above",
  );
  await wait(30_000);
  expect(markings()).toEqual([]);
  await act(async () => scroll(true));
  await wait(seenAfter);
  expect(markings()).toEqual([seen("m3")]);
});

test("who reads far down keeps the list, and gets what follows it", async () => {
  await open(view(pageOf(["m2", "m1"], { unread: 0 })));
  vi.spyOn(window, "scrollY", "get").mockReturnValue(5_000);
  await leaveThem();
  onScreen = false;
  answers[`${api}/notifications?since=m2`] = json(pageOf(["m9", "m3"]));
  answers[`${api}/notifications?since=m9`] = json(pageOf([]));
  const tellIt = await comeBack(view(pageOf(["m9", "m8"], { unread: 2 })));
  await tellIt();
  // There is no stream here, which would catch up sooner.
  await wait(pace.step);
  expect(shown()).toEqual(["m9", "m3", "m2", "m1"]);
  await wait(30_000);
  expect(markings()).toEqual([]);
});

test("if it is not known what is new, one can mark them oneself", async () => {
  await open(view(pageOf(["m1"], { unread: 1 })));
  await leaveThem();
  const tellIt = await comeBack(null);
  await tellIt();
  await wait(30_000);
  expect(shown()).toEqual(["m1"]);
  expect(markings()).toEqual([]);
  await click("Mark as read");
  expect(markings()).toEqual([seen("m1")]);
});

test("a number that was told since the page was asked for stays", async () => {
  answers[counts] = unread(0, 0);
  await open(view(pageOf(["m1"], { unread: 0 })), true);
  await leaveThem();
  const tellIt = await comeBack(view(pageOf(["m1"], { unread: 0 })));
  answers[counts] = unread(4, 0);
  await wait(65_000);
  expect(marks()).toEqual(["4", "4"]);
  await tellIt();
  expect(marks()).toEqual(["4", "4"]);
});

test("a failure is told once and can be tried again", async () => {
  answers[read] = json(
    { error: { code: "permission_missing", message: "It may not." } },
    403,
  );
  await open(view(pageOf(["m1"], { unread: 1 })));
  await wait(seenAfter);
  expect(document.querySelector("[role=alert]")?.textContent).toContain(
    "It may not.",
  );
  await wait(60_000);
  expect(asked).toHaveLength(1);
  answers[read] = json(marked());
  await click("Mark as read");
  expect(asked).toHaveLength(2);
  expect(document.querySelector("main [role=alert]")).toBeNull();
  expect(find("Mark as read")).toBeUndefined();
});

test("marked ones stay so if nobody knows what arrived meanwhile", async () => {
  answers[read] = json(marked([], { unchecked: true }));
  await open(view(pageOf(["m1"], { unread: 1 })));
  await wait(seenAfter);
  expect(document.querySelector("[role=status]")?.textContent).toContain(
    "New ones may have arrived",
  );
  expect(document.querySelector("[role=alert]")).toBeNull();
  expect(marks()).toEqual([]);
  await wait(60_000);
  expect(asked).toHaveLength(1);
});

test("older ones are added, and the link works without it", async () => {
  await open(view(pageOf(["m3", "m2"], { next: "m2", unread: 0 })));
  answers[`${api}/notifications?until=m2`] = json(pageOf(["m1"]));
  expect(find("Show older ones")?.getAttribute("href")).toBe(
    `${page}?until=m2`,
  );
  await click("Show older ones");
  expect(shown()).toEqual(["m3", "m2", "m1"]);
  expect(document.body.textContent).toContain("There are no older ones.");
});

const marks = () =>
  [...document.querySelectorAll(".unread")].map(
    (element) => element.firstChild?.textContent,
  );
const unread = (
  mine: number | null,
  others: number | null,
  followRequests = false,
) =>
  json({
    accounts: [
      { id: "1", account: alice.address, unread: mine, followRequests },
      { id: "3", account: other.address, unread: others, followRequests: true },
    ],
  });

test("unread ones show for each account, and are asked for once a minute", async () => {
  answers[counts] = unread(2, 120);
  history.replaceState(null, "", `${base}/home`);
  await open(home, true);
  // The others in the header, the other in the list, this one below.
  expect(marks()).toEqual(["99+", "2", "99+", "2"]);
  expect(asked).toEqual([counts]);

  // Another page asks for nothing.
  answers[`/api/v1/pages${page}`] = json(view(pageOf(["m2"], { unread: 1 })));
  await act(async () =>
    document
      .querySelector<HTMLElement>(`nav.navigation a[href="${page}"]`)
      ?.click(),
  );
  expect(asked).toEqual([counts, `/api/v1/pages${page}`]);
  expect(marks()).toEqual(["99+", "1", "99+", "1"]);
  // Marked as read.
  await wait(seenAfter);
  expect(marks()).toEqual(["99+", "99+"]);

  // One that is not known now stays as it was.
  answers[counts] = unread(4, null);
  await wait(65_000);
  expect(asked.filter((url) => url === counts)).toHaveLength(2);
  expect(marks()).toEqual(["99+", "4", "99+", "4"]);

  // Nobody looks, so nobody asks.
  await show(false);
  await wait(3_600_000);
  expect(asked.filter((url) => url === counts)).toHaveLength(2);
  await show(true);
  expect(asked.filter((url) => url === counts)).toHaveLength(3);
});

test("without a stream, an old answer does not replace what the page knows", async () => {
  const still = {
    ...alice,
    can: { ...alice.can, live: false, tellsAll: false },
  };
  const newer = view(pageOf(["m1"], { unread: 3 }));
  // mikao has kept this from before somebody asked to follow the account.
  answers[counts] = unread(0, 0);
  onScreen = false;
  await open(
    {
      ...newer,
      account: still,
      accounts: [still],
      page: {
        name: "notifications",
        data: {
          notifications: {
            ...pageOf(["m1"], { unread: 3 }),
            followRequests: true,
          },
          first: true,
        },
      },
    },
    true,
  );
  expect(asked).toEqual([counts]);
  expect(marks()).toEqual(["3", "3"]);
  const link = `a[href="${base}/follow-requests"]`;
  expect(document.querySelector(link)).not.toBeNull();
  // The next one is newer.
  await wait(65_000);
  expect(marks()).toEqual([]);
  expect(document.querySelector(link)).toBeNull();
});

test("a number that was asked for before the mark does not come back", async () => {
  let answer = (_: Response) => {};
  const late = new Promise<Response>((done) => {
    answer = done;
  });
  answers[counts] = () => late as unknown as Response;
  await open(view(pageOf(["m1"], { unread: 1 })), true);
  await wait(seenAfter);
  expect(asked).toEqual([counts, seen("m1")]);
  await act(async () => answer(unread(1, 5)()));
  expect(marks()).toEqual(["5", "5"]);
});

test("follow requests are linked while somebody waits", async () => {
  const link = () =>
    document.querySelector(`a[href="${base}/follow-requests"]`);
  answers[counts] = unread(1, 0, true);
  await open(home, true);
  expect(link()?.textContent).toBe("Follow requests");
  // Not known for a while, and then answered.
  answers[counts] = unread(null, 0);
  await wait(65_000);
  expect(link()).not.toBeNull();
  answers[counts] = unread(1, 0);
  await wait(65_000);
  expect(link()).toBeNull();
});

test("a failure to count is no matter of the page", async () => {
  answers[counts] = json({ error: { code: "busy", message: "Busy." } }, 503);
  await open(home, true);
  expect(marks()).toEqual([]);
  expect(document.querySelector("[role=alert]")).toBeNull();
});

test("the mark for follow requests goes with the last answer", async () => {
  const link = () =>
    document.querySelector('nav.navigation [href$="requests"]');
  const [first, second] = [bobOf("", "u1"), bobOf("", "u2")];
  answers[counts] = json({
    accounts: [
      { id: "1", account: alice.address, unread: 0, followRequests: true },
    ],
  });
  for (const { id } of [first, second]) {
    answers[`${api}/follow-requests/${id}/accept`] = () =>
      new Response(null, { status: 204 });
  }
  const requests = { items: [{ user: first }, { user: second }], next: null };
  await open(
    viewOf({ name: "follow-requests", data: { requests, first: true } }),
    true,
  );
  expect(link()).not.toBeNull();
  await click("Accept");
  expect(link()).not.toBeNull();
  await click("Accept");
  expect(link()).toBeNull();
});
