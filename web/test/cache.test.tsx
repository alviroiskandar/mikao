// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { App } from "../src/App";
import { forgetAccounts, noticeReader } from "../src/accounts";
import { isKept, type Left, limits, PageCache } from "../src/cache";
import { tell } from "../src/happened";
import type {
  Account,
  Note,
  NotePage,
  Page,
  Reply,
  View,
} from "../src/pagedata.gen";
import { nextPages, preloading } from "../src/preload";
import {
  accounts,
  bobOf,
  connection,
  profileWith,
  reader,
  relation,
  pages as samples,
} from "./pages";

const alice: Account = { ...(accounts[0] as Account), state: "active" };
const other: Account = { ...alice, id: "7", address: "carol@other.example" };
const base = "/a/alice@misskey.example";
const api = "/api/v1/accounts/alice@misskey.example";
const pages = `/api/v1/pages${base}`;

const viewOf = (page: Page, account = alice): View => ({
  theme: "system",
  user: reader("alice"),
  page,
  account,
  accounts: [alice, other],
});
const note = (id: string, more: Partial<Note> = {}) =>
  noteWith({ id, text: `text ${id}`, ...more });
const pageOf = (
  items: (string | Note)[],
  next: string | null = null,
): NotePage => {
  const notes = items.map((item) =>
    typeof item === "string" ? note(item) : item,
  );
  return { items: notes, next, newer: notes[0]?.id ?? null };
};
const timeline = (
  items: (string | Note)[],
  next: string | null = null,
  name: "home" | "local" = "home",
  account = alice,
) =>
  viewOf(
    {
      name: "timeline",
      data: { name, notes: pageOf(items, next), first: true },
    },
    account,
  );
const problem = (code: string, message: string) =>
  viewOf({ name: "server-problem", data: { code, message, retryAt: null } });

let root: Root;
const leave = vi.fn();
/** Answers by URL, the last one again and again. */
let answers: Record<string, (() => Response | Promise<Response>)[]>;
let asked: string[];
/** Whether the top of the page is on the screen. */
let scrolled: number;
/** The ids of the notes that are on the screen, and who watches. */
let watchers: Set<{ look: (ids: string[]) => void }>;

const json =
  (body: unknown, status = 200) =>
  () =>
    Response.json(body, { status });
/** An answer that comes when it is told to. */
function later(body: unknown, status = 200) {
  let give = () => {};
  const given = new Promise<void>((done) => {
    give = done;
  });
  return {
    answer: () => given.then(json(body, status)),
    give: () => act(async () => give()),
  };
}

async function open(view: View, path = "/home", ahead = false) {
  history.replaceState(null, "", base + path);
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () =>
    root.render(<App view={view} leave={leave} ahead={ahead} />),
  );
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    asked.push(init?.method ? `${init.method} ${url}` : url);
    const given = answers[url];
    const answer = given && given.length > 1 ? given.shift() : given?.[0];
    if (answer === undefined) throw new Error(`unexpected: ${url}`);
    return answer();
  });
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("scrollBy", vi.fn());
  vi.stubGlobal("CSS", { escape: (value: string) => value });
  watchers = new Set();
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      private targets: HTMLElement[] = [];
      constructor(private call: (entries: object[]) => void) {
        watchers.add(this);
      }
      observe(target: HTMLElement) {
        this.targets.push(target);
      }
      disconnect() {
        watchers.delete(this);
      }
      look(ids: string[]) {
        const entries = this.targets
          .filter(({ dataset }) => dataset.anchor)
          .map((target) => ({
            target,
            isIntersecting: ids.includes(target.dataset.anchor ?? ""),
          }));
        if (entries.length > 0) this.call(entries);
      }
    },
  );
  scrolled = 0;
  vi.spyOn(window, "scrollY", "get").mockImplementation(() => scrolled);
  document.body.innerHTML = '<div id="root"></div>';
  localStorage.clear();
  answers = { [api]: [json({ ...connection, id: alice.id, state: "active" })] };
  asked = [];
  leave.mockClear();
});

afterEach(async () => {
  await act(async () => root?.unmount());
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const shown = () =>
  [...document.querySelectorAll("main .notes > [data-anchor]")].map((e) =>
    e.getAttribute("data-anchor"),
  );
const main = () => document.querySelector("main") as HTMLElement;
const text = () => main().textContent ?? "";
const title = () => document.querySelector("main h1")?.textContent;
const wait = (time: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(time);
  });
async function follow(path: string) {
  await act(async () => {
    const link = document.querySelector<HTMLElement>(`a[href="${path}"]`);
    if (link === null) throw new Error(`no link to ${path}`);
    link.click();
  });
}
async function press(label: string) {
  await act(async () => {
    const found = [
      ...document.querySelectorAll<HTMLElement>("main a, main button"),
    ].find((element) => element.textContent === label);
    if (found === undefined) throw new Error(`no "${label}"`);
    found.click();
  });
}
async function goBack() {
  await act(async () => {
    const popped = new Promise((done) =>
      addEventListener("popstate", done, { once: true }),
    );
    history.back();
    await vi.advanceTimersByTimeAsync(50);
    await popped;
  });
}
/** What the browser does when another tab has logged out. */
const logOutElsewhere = () =>
  act(async () => {
    localStorage.clear();
    dispatchEvent(new StorageEvent("storage", { key: "mikao:reader" }));
  });

/** Shows Home and then Local, both from mikao. */
async function visitBoth(home = timeline(["n5", "n4"], "n4")) {
  await open(home);
  answers[`${pages}/local`] = [json(timeline(["l1"], null, "local"))];
  await follow(`${base}/local`);
  expect(shown()).toEqual(["l1"]);
  asked = [];
}

test("a page shows at once when one goes there again, and catches up", async () => {
  await visitBoth(timeline(["n5", "n4", "n3"], "n3"));
  const home = later(timeline(["n6", note("n5", { text: "new" }), "n3"], "n3"));
  answers[`${pages}/home`] = [home.answer];
  scrolled = 500;
  await follow(`${base}/home`);
  expect(title()).toBe("Home");
  expect(shown()).toEqual(["n5", "n4", "n3"]);
  expect(main().getAttribute("aria-busy")).toBe("false");
  // It has asked whether the reader may see it, and how it is now.
  expect(asked).toEqual([api, `${pages}/home`]);

  await home.give();
  // n4 was deleted, and n5 has changed.
  expect(shown()).toEqual(["n6", "n5", "n3"]);
  expect(text()).toContain("new");
  expect(text()).not.toContain("text n5");
  expect(document.querySelector(".new-above")?.textContent).toBe(
    "1 new note above",
  );
  // The way back is as quick.
  asked = [];
  await goBack();
  expect(shown()).toEqual(["l1"]);
  expect(asked).toEqual([api, `${pages}/local`]);
});

test("new notes show at the top if that is where the reader left", async () => {
  await visitBoth();
  answers[`${pages}/home`] = [json(timeline(["n6", "n5", "n4"], "n4"))];
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n6", "n5", "n4"]);
  expect(document.querySelector(".new-above")).toBeNull();
});

test("after a long time, the newest replace the list or lead to it", async () => {
  await visitBoth();
  answers[`${pages}/home`] = [json(timeline(["n99", "n98"], "n98"))];
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n99", "n98"]);

  // Who reads further down stays there.
  await follow(`${base}/local`);
  answers[`${pages}/home`] = [json(timeline(["n999"], "n999"))];
  scrolled = 500;
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n99", "n98"]);
});

test("notes that were loaded later stay, and are asked for once they are seen", async () => {
  await open(timeline(["n9", "n8"], "n8"));
  answers[`${api}/timelines/home?until=n8`] = [
    json(pageOf(["n7", "n6", "n5"], "n5")),
  ];
  await press("Show older notes");
  answers[`${pages}/local`] = [json(timeline(["l1"], null, "local"))];
  await follow(`${base}/local`);
  answers[`${pages}/home`] = [json(timeline(["n9", "n8"], "n8"))];
  scrolled = 500;
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n9", "n8", "n7", "n6", "n5"]);

  asked = [];
  answers[`${api}/timelines/home?until=n7`] = [
    json(pageOf([note("n6", { text: "edited" })], "n6")),
  ];
  await act(async () => {
    for (const watcher of watchers) watcher.look(["n6"]);
  });
  expect(asked).toEqual([]);
  await wait(1_000);
  expect(asked).toEqual([`GET ${api}/timelines/home?until=n7`]);
  expect(text()).toContain("edited");
  expect(shown()).toEqual(["n9", "n8", "n7", "n6", "n5"]);
  // It is not asked for again.
  await act(async () => {
    for (const watcher of watchers) watcher.look(["n6"]);
  });
  await wait(1_000);
  expect(asked).toHaveLength(1);
});

test("a click on the tab that shows goes to the top, and loads nothing", async () => {
  await visitBoth();
  const { length } = history;
  // The other link there loads the page again.
  await act(async () =>
    document.querySelector<HTMLElement>(".tabs a[aria-current]")?.click(),
  );
  expect(asked).toEqual([]);
  expect(history.length).toBe(length);
  expect(scrollTo).toHaveBeenLastCalledWith(0, 0);
});

test("a server that fails for now does not take the page away", async () => {
  await visitBoth();
  answers[`${pages}/home`] = [
    json(problem("server_unavailable", "It is down."), 503),
  ];
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n5", "n4"]);
  answers[`${pages}/home`] = [
    json(
      { ...problem("", ""), user: null, page: { name: "server-error" } },
      500,
    ),
  ];
  await goBack();
  answers[`${pages}/local`] = [() => Promise.reject(new Error("offline"))];
  answers[api] = [() => Promise.reject(new Error("offline"))];
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n5", "n4"]);
  expect(leave).not.toHaveBeenCalled();
});

const refresher = () =>
  document.querySelector<HTMLElement>("main .refresh") as HTMLElement;

test("one can load a page anew, which keeps it if that fails", async () => {
  await visitBoth(timeline(["n5", "n4"], "n4"));
  const first = later(problem("rate_limited", "Not so often."), 429);
  const second = later(timeline(["n7"], "n7", "local"));
  answers[`${pages}/local`] = [first.answer, second.answer];
  await press("Look for notes");
  expect(refresher().ariaBusy ?? refresher().getAttribute("aria-busy")).toBe(
    "true",
  );
  expect(refresher().title).toBe("Loading");
  await first.give();
  expect(refresher().getAttribute("aria-busy")).toBe("false");
  expect(shown()).toEqual(["l1"]);
  expect(document.querySelector("main [role=alert]")?.textContent).toBe(
    "This page may be old. Not so often.",
  );
  await press("Look for notes");
  expect(shown()).toEqual(["l1"]);
  await second.give();
  expect(shown()).toEqual(["n7"]);
  expect(document.querySelector("main [role=alert]")).toBeNull();
});

test("a page that comes from memory says that it is asked for again", async () => {
  await visitBoth();
  const home = later(problem("server_unavailable", "It is down."), 503);
  answers[`${pages}/home`] = [home.answer];
  await follow(`${base}/home`);
  expect(refresher().getAttribute("aria-busy")).toBe("true");
  await home.give();
  expect(refresher().getAttribute("aria-busy")).toBe("false");
  expect(document.querySelector("main [role=alert]")?.textContent).toBe(
    "This page may be old. It is down.",
  );
});

test("a page that the server does not show any more goes", async () => {
  await visitBoth();
  answers[`${pages}/home`] = [
    json(problem("timeline_off", "It is turned off."), 403),
  ];
  await follow(`${base}/home`);
  expect(shown()).toEqual([]);
  expect(title()).toBe("This timeline is turned off");
});

test.each([
  ["it was disabled", { ...connection, id: "1", state: "disabled" }, 200],
  ["another user has connected it", { ...connection, id: "9" }, 200],
  ["it is gone", { error: { code: "not_found", message: "Gone." } }, 404],
])("a page disappears if %s", async (_, answer, status) => {
  await visitBoth();
  const allowed = later(answer, status);
  answers[api] = [allowed.answer];
  const home = later(timeline(["n9"]));
  answers[`${pages}/home`] = [home.answer];
  await follow(`${base}/home`);
  expect(shown()).toEqual(["n5", "n4"]);
  await allowed.give();
  expect(shown()).toEqual([]);
  await home.give();
  expect(shown()).toEqual(["n9"]);
});

test("a page disappears at once if the session has ended", async () => {
  await visitBoth();
  const ended = { error: { code: "not_logged_in", message: "You are not." } };
  answers[api] = [json(ended, 401)];
  answers[`${pages}/home`] = [later(null).answer];
  await follow(`${base}/home`);
  expect(shown()).toEqual([]);
  expect(leave).toHaveBeenCalledWith(location.href);
});

test("after a logout in another tab, nothing kept shows", async () => {
  await visitBoth();
  // An answer that is on its way must not bring anything back.
  const home = later(timeline(["n6", "n5"]));
  answers[`${pages}/home`] = [home.answer];
  await follow(`${base}/home`);
  await logOutElsewhere();
  await home.give();
  const ended = { error: { code: "not_logged_in", message: "You are not." } };
  const local = later(ended, 401);
  answers[`${pages}/local`] = [local.answer];
  asked = [];
  await follow(`${base}/local`);
  expect(shown()).not.toContain("l1");
  expect(asked).toEqual([`${pages}/local`]);
  await local.give();
  expect(leave).toHaveBeenCalled();
});

test("somebody else gets nothing of the first reader", async () => {
  await visitBoth();
  // The other tab has written down who is logged in now.
  await act(async () => localStorage.setItem("mikao:reader", "bob"));
  const home = later({
    ...timeline(["b1"], null, "home", { ...alice, id: "9" }),
    user: reader("bob"),
  });
  answers[`${pages}/home`] = [home.answer];
  answers[api] = [json({ ...connection, id: "9" })];
  await follow(`${base}/home`);
  expect(shown()).not.toContain("n5");
  await home.give();
  expect(shown()).toEqual(["b1"]);
});

test("without a proof of the session, mikao is asked first", async () => {
  await visitBoth();
  answers[`${api}/timelines/local?since=l1`] = [json(pageOf([]))];
  await wait(limits.proof);
  asked = [];
  const allowed = later({ ...connection, id: alice.id, state: "active" });
  answers[api] = [allowed.answer];
  answers[`${pages}/home`] = [json(timeline(["n6", "n5"], "n5"))];
  await follow(`${base}/home`);
  expect(title()).toBe("Local");
  expect(asked).toEqual([api]);
  await allowed.give();
  expect(title()).toBe("Home");
  expect(shown()).toEqual(["n6", "n5", "n4"]);
});

test("what one does to a note is not undone by an older answer", async () => {
  await visitBoth();
  const home = later(timeline(["n5", "n4"], "n4"));
  answers[`${pages}/home`] = [home.answer];
  const reaction = {
    reaction: "\u{1f44d}",
    url: "",
    count: 1,
    mine: true,
    usable: true,
  };
  const done = later({ note: note("n5", { reactions: [reaction] }) });
  answers[`${api}/notes/n5/reaction`] = [done.answer];
  await follow(`${base}/home`);
  answers[`${api}/emojis`] = [json({ items: [] })];
  answers[`${api}/recent-emojis`] = [json({ items: [] })];
  await press("React");
  await act(async () => {
    [...document.querySelectorAll<HTMLElement>("main button")]
      .find((button) => button.textContent === "\u{1f44d}")
      ?.click();
  });
  const isMine = () =>
    document.querySelector(".reactions [aria-pressed=true]") !== null;
  expect(isMine()).toBe(true);
  await wait(3_000);
  await home.give();
  await done.give();
  expect(isMine()).toBe(true);
  // Nor on a page that has the same note.
  await follow(`${base}/local`);
  await follow(`${base}/home`);
  expect(isMine()).toBe(true);
});

test("what one follows does not show otherwise on a kept page", async () => {
  const profile = (following: boolean, end = "") =>
    viewOf({
      name: "user-profile",
      data: {
        profile: profileWith({ relation: { ...relation, following } }),
        notes: pageOf([]),
        withReplies: end !== "",
        first: true,
      },
    });
  await open(profile(false), "/users/bob");
  answers[`${pages}/users/bob/with-replies`] = [json(profile(false, "r"))];
  await follow(`${base}/users/bob/with-replies`);
  const { profile: after } = (
    profile(true).page as Extract<Page, { name: "user-profile" }>
  ).data;
  answers[`${api}/users/u2/follow`] = [json({ profile: after })];
  await press("Follow");
  expect(text()).toContain("Unfollow");
  const first = later(profile(true));
  answers[`${pages}/users/bob`] = [first.answer];
  asked = [];
  await follow(`${base}/users/bob`);
  // The old page would offer to follow.
  expect(asked).toEqual([`${pages}/users/bob`]);
  await first.give();
  expect(text()).toContain("Unfollow");
});

test("the refresh takes neither the focus nor what is being written", async () => {
  await visitBoth();
  const home = later(timeline(["n6", "n4"], "n4"));
  answers[`${pages}/home`] = [home.answer];
  await follow(`${base}/home`);
  const field = document.createElement("textarea");
  document.querySelector("[data-anchor=n5]")?.append(field);
  field.focus();
  await home.give();
  // The server has n5 no longer, but the reader is writing there.
  expect(shown()).toEqual(["n6", "n5", "n4"]);
  expect(document.activeElement).toBe(field);
});

test("replies that were loaded stay in a thread", async () => {
  const reply = (id: string): Reply => ({ note: note(id), replies: null });
  const thread = (ids: string[], next: string | null) =>
    viewOf({
      name: "note",
      data: {
        thread: {
          note: note("n5", { repliesCount: 3 }),
          ancestors: [],
          replies: { items: ids.map(reply), next },
        },
        first: true,
      },
    });
  await open(timeline(["n5"]));
  answers[`${pages}/notes/n5`] = [json(thread(["r1", "r2"], "r2"))];
  await follow(`${base}/notes/n5`);
  answers[`${api}/notes/n5/replies?after=r2`] = [
    json({ items: [reply("r3")], next: null }),
  ];
  await press("Show more replies");
  answers[`${pages}/home`] = [json(timeline(["n5"]))];
  await goBack();
  const again = later(thread(["r2"], "r2"));
  answers[`${pages}/notes/n5`] = [
    json(thread(["r0", "r2"], "r2")),
    again.answer,
  ];
  const replies = () =>
    [...document.querySelectorAll("main .notes [data-anchor]")].map((element) =>
      element.getAttribute("data-anchor"),
    );
  await follow(`${base}/notes/n5`);
  expect(replies()).toEqual(["r0", "r2", "r3"]);
  await goBack();
  // The next time, they are there at once.
  await follow(`${base}/notes/n5`);
  expect(replies()).toEqual(["r0", "r2", "r3"]);
  await again.give();
  expect(replies()).toEqual(["r2", "r3"]);
});

test("who was answered stays while the page is asked for again", async () => {
  const requests = (ids: string[]) =>
    viewOf({
      name: "follow-requests",
      data: {
        requests: {
          items: ids.map((id) => ({ user: bobOf("", id) })),
          next: null,
        },
        first: true,
      },
    });
  await open(requests(["u2", "u3"]), "/follow-requests");
  answers[`${pages}/home`] = [json(timeline(["n5"]))];
  await follow(`${base}/home`);
  const again = later(requests(["u3"]));
  answers[`${pages}/follow-requests`] = [again.answer];
  await goBack();
  answers[`${api}/follow-requests/u2/accept`] = [
    () => new Response(null, { status: 204 }),
  ];
  await press("Accept");
  await again.give();
  expect(shown()).toEqual(["u2", "u3"]);
  expect(text()).toContain("They follow this account now.");
});

test("every page that is kept can be loaded anew", async () => {
  for (const page of samples.filter(isKept)) {
    await open(viewOf(page));
    expect([page.name, refresher() !== null]).toEqual([page.name, true]);
    await act(async () => root.unmount());
  }
});

/** Clicks on the tab of the page that shows. */
const pressTab = () =>
  act(async () =>
    document.querySelector<HTMLElement>(".tabs a[aria-current]")?.click(),
  );

test("who changes their mind on the way still gets the page as it is now", async () => {
  await visitBoth();
  const home = later(timeline(["n6", "n5"], "n5"));
  answers[`${pages}/home`] = [home.answer];
  await follow(`${base}/home`);
  answers[`${pages}/social`] = [later(null).answer];
  await follow(`${base}/social`);
  await pressTab();
  await home.give();
  expect(title()).toBe("Home");
  expect(shown()).toEqual(["n6", "n5", "n4"]);
});

test("nor does another page on the way keep an old one from going", async () => {
  await visitBoth();
  const ended = { error: { code: "not_logged_in", message: "You are not." } };
  const answer = later(ended, 401);
  answers[api] = [answer.answer];
  answers[`${pages}/home`] = [later(null).answer];
  await follow(`${base}/home`);
  answers[`${pages}/social`] = [later(null).answer];
  await follow(`${base}/social`);
  await answer.give();
  expect(shown()).toEqual([]);
  expect(leave).toHaveBeenCalled();
});

test("a page that is going back to another one can be asked for", async () => {
  await visitBoth();
  // As if so many pages had been visited since that Home is not kept.
  await act(async () => tell({ what: "forgotten" }));
  answers[`${pages}/home`] = [later(null).answer];
  await goBack();
  expect(title()).toBe("Local");
  expect(location.pathname).toBe(`${base}/home`);
  answers[`${pages}/local`] = [json(timeline(["l2", "l1"], null, "local"))];
  await pressTab();
  expect(location.pathname).toBe(`${base}/local`);
  expect(shown()).toEqual(["l2", "l1"]);
});

test("older notes that are asked for while the page is renewed are added", async () => {
  await visitBoth();
  const home = later(timeline(["n6", "n5", "n4"], "n4"));
  answers[`${pages}/home`] = [home.answer];
  const older = later(pageOf(["n3"], "n3"));
  answers[`${api}/timelines/home?until=n4`] = [older.answer];
  await follow(`${base}/home`);
  await press("Show older notes");
  await home.give();
  await older.give();
  expect(shown()).toEqual(["n6", "n5", "n4", "n3"]);
});

test("following somebody holds against what was read meanwhile", async () => {
  const profile = (following: boolean) =>
    viewOf({
      name: "user-profile",
      data: {
        profile: profileWith({ relation: { ...relation, following } }),
        notes: pageOf([]),
        withReplies: false,
        first: true,
      },
    });
  await open(profile(false), "/users/bob");
  answers[`${pages}/home`] = [json(timeline(["n5"]))];
  await follow(`${base}/home`);
  const again = later(profile(false));
  answers[`${pages}/users/bob`] = [again.answer];
  await goBack();
  const { data } = profile(true).page as Extract<
    Page,
    { name: "user-profile" }
  >;
  const done = later({ profile: data.profile });
  answers[`${api}/users/u2/follow`] = [done.answer];
  await press("Follow");
  // mikao has read this before the server knew, but it is asked for again.
  await again.give();
  await done.give();
  expect(text()).toContain("Unfollow");
});

test("a list of users keeps what was loaded, each time", async () => {
  const list = (ids: string[], next: string | null) => ({
    items: ids.map((id) => ({ user: bobOf("", id), relation: null })),
    next,
  });
  const followers = (ids: string[], next: string | null) =>
    viewOf({
      name: "user-list",
      data: {
        profile: profileWith(),
        list: "followers",
        users: list(ids, next),
        hidden: false,
        first: true,
      },
    });
  await open(followers(["u9", "u8"], "f8"), "/users/bob/followers");
  answers[`${api}/users/u2/followers?after=f8`] = [json(list(["u7"], "f7"))];
  await press("Show more");
  answers[`${pages}/home`] = [json(timeline(["n5"]))];
  await follow(`${base}/home`);
  const again = later(followers(["u11", "u10", "u9"], "f9"));
  answers[`${pages}/users/bob/followers`] = [
    json(followers(["u10", "u9", "u8"], "f8")),
    again.answer,
  ];
  await goBack();
  expect(shown()).toEqual(["u10", "u9", "u8", "u7"]);
  await follow(`${base}/home`);
  await goBack();
  expect(shown()).toEqual(["u10", "u9", "u8", "u7"]);
  await again.give();
  expect(shown()).toEqual(["u11", "u10", "u9", "u8", "u7"]);
});

const left = (name: "timeline" | "scheduled" | "note", moment = 0): Left => ({
  page: { name } as Page,
  kept: new Map(),
  position: { anchor: undefined, top: 0, scrolled: 0 },
  moment,
  at: Date.now(),
});
function cacheOf(...pages: [Account, string, Left][]) {
  const cache = new PageCache();
  const end = cache.listen();
  for (const page of pages) cache.put(...page);
  return { cache, end };
}
const changed = (path: string, accountId: string | null = alice.id) =>
  tell({ what: "changed", accountId, path });

test.each([
  ["/notes", "timeline scheduled note"],
  ["/notes/n1/reaction", "timeline scheduled note"],
  ["/renotes/n1", "timeline scheduled note"],
  ["/notifications/read", "timeline scheduled note"],
  ["/files", "timeline scheduled note"],
  ["/recent-emojis", "timeline scheduled note"],
  ["/users/u1/follow", "scheduled note"],
  ["/users/u1/follow-request", "scheduled note"],
  ["/follow-requests/u1/accept", "scheduled note"],
  ["/scheduled", "timeline note"],
  ["/scheduled/7?version=2", "timeline note"],
  ["/disable", ""],
  ["", ""],
  ["/something/new", ""],
])("after a change with %j, right are: %s", (path, right) => {
  const names = ["timeline", "scheduled", "note"] as const;
  const { cache, end } = cacheOf(
    ...names.map((name): [Account, string, Left] => [alice, name, left(name)]),
    [other, "timeline", left("timeline")],
  );
  changed(path);
  const found = () => names.filter((name) => cache.take(alice, name)).join(" ");
  expect(found()).toBe(right);
  // Nor can one that shows at the time be kept later.
  for (const name of names) cache.put(alice, name, left(name));
  expect(found()).toBe(right);
  expect(cache.take(other, "timeline")).toBeDefined();
  end();
});

test.each([
  ["/me/crossposts", "timeline scheduled"],
  ["/me/crossposts/check", "timeline scheduled"],
  ["/me/crossposts/outcomes", "timeline scheduled"],
  ["/me/crossposts/deletions", "timeline scheduled"],
  ["/me/crossposts/scheduled", "timeline"],
  ["/me/crossposts/scheduled/cancel", "timeline"],
  ["/me/account-sets", "timeline scheduled"],
  ["/me/account-sets/7", "timeline scheduled"],
])("with several accounts, right are after %j: %s", (path, right) => {
  const names = ["timeline", "scheduled"] as const;
  const { cache, end } = cacheOf(
    ...[alice, other].flatMap((account) =>
      names.map((name): [Account, string, Left] => [account, name, left(name)]),
    ),
  );
  changed(path, null);
  for (const account of [alice, other]) {
    const found = () =>
      names.filter((name) => cache.take(account, name)).join(" ");
    expect(found()).toBe(right);
    // Nor can one that shows at the time be kept later.
    for (const name of names) cache.put(account, name, left(name));
    expect(found()).toBe(right);
  }
  end();
});

test("what belongs to no account makes everything wrong", () => {
  const { cache, end } = cacheOf([alice, "home", left("timeline")]);
  changed("/me/columns", null);
  expect(cache.take(alice, "home")).toBeDefined();
  changed("/me/password", null);
  expect(cache.take(alice, "home")).toBeUndefined();
  cache.put(alice, "home", left("timeline", cache.moment));
  forgetAccounts();
  expect(cache.take(alice, "home")).toBeUndefined();
  end();
});

test("the cache has limits, and gives each their own state", () => {
  const { cache, end } = cacheOf();
  for (let i = 0; i <= limits.pages; i++) {
    cache.put(alice, `${i}`, left("timeline"));
  }
  expect(cache.take(alice, "0")).toBeUndefined();
  expect(cache.take(alice, "1")).toBeDefined();
  expect(cache.take(other, "1")).toBeUndefined();
  cache.take(alice, "1")?.kept.set("a", 1);
  expect(cache.take(alice, "1")?.kept.size).toBe(0);
  vi.advanceTimersByTime(limits.age + 1);
  expect(cache.take(alice, "1")).toBeUndefined();
  end();
});

test("the session is proved for a short time, by both clocks", () => {
  const { cache, end } = cacheOf();
  noticeReader(viewOf({ name: "front", data: {} }));
  const prove = () => tell({ what: "proved", at: performance.now() });
  expect(cache.isProved()).toBe(false);
  prove();
  expect(cache.isProved()).toBe(true);
  // The computer was asleep.
  vi.setSystemTime(Date.now() + limits.proof);
  expect(cache.isProved()).toBe(false);
  prove();
  vi.setSystemTime(Date.now() - 1_000);
  expect(cache.isProved()).toBe(false);
  prove();
  tell({ what: "doubted" });
  expect(cache.isProved()).toBe(false);
  prove();
  localStorage.setItem("mikao:reader", "bob");
  expect(cache.isProved()).toBe(false);
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw new Error("not allowed");
  });
  expect(cache.isProved()).toBe(false);
  end();
});

/** The pages that are loaded ahead from Home, which other tests go without. */
function answerAhead() {
  answers[`${pages}/notifications`] = [json(problem("unavailable", "Down."))];
  answers[`${pages}/local`] = [json(timeline(["l1"], null, "local"))];
  answers[`${pages}/social`] = [json(timeline(["s1"]))];
  answers[`${pages}/global`] = [json(timeline(["g1"]))];
  answers[`${pages}/users/alice`] = [
    json(problem("not_found_on_server", "There is none.")),
  ];
  answers["/api/v1/pages/a/carol@other.example/home"] = [
    json(timeline(["c1"], null, "home", other)),
  ];
}

test("the pages that one goes to next are there already", async () => {
  answerAhead();
  await open(timeline(["n1"]), "/home", true);
  // The page itself comes first, and is not loaded again.
  expect(asked).toEqual([]);
  await wait(preloading.pause);
  expect(asked).toEqual([
    `${pages}/notifications`,
    `${pages}/local`,
    `${pages}/social`,
    `${pages}/global`,
    `${pages}/users/alice`,
    "/api/v1/pages/a/carol@other.example/home",
  ]);
  expect(shown()).toEqual(["n1"]);

  asked = [];
  const local = later(timeline(["l2", "l1"], null, "local"));
  answers[`${pages}/local`] = [local.answer];
  await follow(`${base}/local`);
  expect(shown()).toEqual(["l1"]);
  expect(main().getAttribute("aria-busy")).toBe("false");
  await local.give();
  expect(shown()).toEqual(["l2", "l1"]);
  // Nothing is loaded ahead a second time.
  await wait(preloading.pause);
  expect(asked.filter((url) => url.includes("/pages/"))).toEqual([
    `${pages}/local`,
  ]);
});

test("who goes to a page that is on its way waits for that", async () => {
  answerAhead();
  const local = later(timeline(["l1"], null, "local"));
  answers[`${pages}/local`] = [local.answer];
  await open(timeline(["n1"]), "/home", true);
  await wait(preloading.pause);
  asked = [];
  await follow(`${base}/local`);
  expect(main().getAttribute("aria-busy")).toBe("true");
  expect(asked.filter((url) => url === `${pages}/local`)).toEqual([]);
  await local.give();
  expect(shown()).toEqual(["l1"]);
});

test("a page that could not be loaded ahead is loaded when one goes there", async () => {
  answerAhead();
  answers[`${pages}/local`] = [
    json(problem("unavailable", "Down.")),
    json(timeline(["l1"], null, "local")),
  ];
  await open(timeline(["n1"]), "/home", true);
  await wait(preloading.pause);
  await follow(`${base}/local`);
  expect(shown()).toEqual(["l1"]);
});

test("nothing is loaded ahead for somebody else, or to save data", async () => {
  answerAhead();
  answers[`${pages}/local`] = [
    json({ ...timeline(["x1"], null, "local"), user: reader("bob") }),
    json(timeline(["l1"], null, "local")),
  ];
  await open(timeline(["n1"]), "/home", true);
  await wait(preloading.pause);
  await follow(`${base}/local`);
  expect(shown()).toEqual(["l1"]);

  await act(async () => root.unmount());
  const connection = { configurable: true, value: { saveData: true } };
  Object.defineProperty(navigator, "connection", connection);
  document.body.innerHTML = '<div id="root"></div>';
  asked = [];
  await open(timeline(["n1"]), "/home", true);
  await wait(preloading.pause);
  expect(asked).toEqual([]);
  Reflect.deleteProperty(navigator, "connection");
});

test("what an account may not read is not loaded ahead", () => {
  const paths = (account: Account) =>
    nextPages(account, [account, other]).map(({ path }) => path);
  expect(paths(alice)).toContain(`${base}/notifications`);
  expect(paths({ ...alice, lacks: ["read:notifications"] })).not.toContain(
    `${base}/notifications`,
  );
  // Only what others have can be of use then.
  expect(paths({ ...alice, state: "disabled" })).toEqual([
    "/a/carol@other.example/home",
  ]);
});

test("pages that were loaded ahead take the place of none", () => {
  const { cache, end } = cacheOf();
  for (let i = 0; i < limits.pages; i++) {
    cache.put(alice, `${i}`, left("timeline"));
  }
  const { page, moment, at } = left("timeline");
  cache.add(alice, "ahead", { page, moment, at });
  expect(cache.has(alice, "0")).toBe(true);
  expect(cache.has(alice, "ahead")).toBe(false);
  end();
});
