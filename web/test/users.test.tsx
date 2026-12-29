// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { App } from "../src/App";
import type { Page, Profile, View } from "../src/pagedata.gen";
import { checkConnection } from "./connection";
import { accounts, bobOf, profileWith, reader, relation } from "./pages";

const alice = accounts[0] as View["accounts"][0];
const base = "/a/alice@misskey.example";
const api = "/api/v1/accounts/alice@misskey.example";

const viewOf = (page: Page): View => ({
  theme: "system",
  user: reader("alice"),
  page,
  account: alice,
  accounts: accounts.map((account) => ({ ...account, state: "active" })),
});
const profileView = (profile: Profile) =>
  viewOf({
    name: "user-profile",
    data: {
      profile,
      notes: { items: [noteWith({ text: "a note" })], next: null, newer: "n1" },
      withReplies: false,
      first: true,
    },
  });

let root: Root;
/** Answers by method and URL. A test fails if another one is asked. */
let answers: Record<string, () => Response>;
const asked = vi.fn();

const json =
  (body: unknown, status = 200) =>
  () =>
    Response.json(body, { status });

async function open(view: View) {
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () => root.render(<App view={view} leave={() => {}} />));
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", async (url: string, init?: RequestInit) => {
    checkConnection(url, init);
    const request = `${init?.method ?? "GET"} ${url}`;
    asked(request);
    const answer = answers[request];
    if (answer === undefined) throw new Error(`unexpected: ${request}`);
    return answer();
  });
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal("scrollBy", vi.fn());
  // jsdom has no dialogs.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
  history.replaceState(null, "", `${base}/users/bob`);
  document.body.innerHTML = '<div id="root"></div>';
  answers = {};
  asked.mockClear();
});

afterEach(async () => {
  await act(async () => root.unmount());
});

const main = () => document.querySelector("main") as HTMLElement;
const text = () => main().textContent;
/** Without those of the notes. */
const labels = () =>
  [...main().querySelectorAll("button")]
    .filter((b) => b.closest("article.note") === null)
    .map((b) => b.textContent);

async function click(label: string) {
  const found = [...main().querySelectorAll("a, button")].filter(
    (element) => element.textContent === label,
  );
  // The button of a dialog comes last.
  const target = found.at(-1);
  if (target === undefined) throw new Error(`no "${label}"`);
  await act(async () =>
    target.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true }),
    ),
  );
}

test("following shows what it led to, and the notes stay", async () => {
  await open(profileView(profileWith({ locked: true })));
  const follow = `POST ${api}/users/u2/follow`;
  answers[follow] = json({
    profile: profileWith({
      locked: true,
      relation: { ...relation, requested: true },
    }),
  });
  await click("Ask to follow");
  expect(text()).toContain("They have not answered yet.");
  expect(labels()).toEqual(["Cancel request"]);

  // They accepted before the request was taken back.
  answers[`DELETE ${api}/users/u2/follow-request`] = json({
    profile: profileWith({
      locked: true,
      relation: { ...relation, following: true },
      followersCount: 4,
    }),
  });
  await click("Cancel request");
  expect(text()).toContain("This account follows them.");
  expect(labels()).toEqual(["Unfollow"]);
  expect(text()).toContain("Followers (4)");

  asked.mockClear();
  await click("Unfollow");
  expect(asked).not.toHaveBeenCalled();
  expect(text()).toContain("it has to ask them");
  answers[`DELETE ${api}/users/u2/follow`] = json({ profile: profileWith() });
  await click("Unfollow");
  expect(asked.mock.calls).toEqual([[`DELETE ${api}/users/u2/follow`]]);
  expect(labels()).toEqual(["Follow"]);
  expect(text()).toContain("a note");
});

test("the limit on following is told, and the button stays", async () => {
  await open(profileView(profileWith()));
  const message = "The server does not allow this so often. Try in 30 minutes.";
  answers[`POST ${api}/users/u2/follow`] = json(
    { error: { code: "rate_limited", message } },
    429,
  );
  await click("Follow");
  expect(main().querySelector("[role=alert]")?.textContent).toBe(message);
  expect(labels()).toEqual(["Follow"]);
});

test("the page is loaded again if the result is not known", async () => {
  await open(profileView(profileWith()));
  const page = `GET /api/v1/pages${base}/users/bob`;
  const following = profileWith({ relation: { ...relation, following: true } });
  answers[page] = json(profileView(following));
  answers[`POST ${api}/users/u2/follow`] = json({ profile: null });
  await click("Follow");
  expect(labels()).toEqual(["Unfollow"]);

  answers[`DELETE ${api}/users/u2/follow`] = json(
    { error: { code: "outcome_unknown", message: "Who knows." } },
    503,
  );
  answers[page] = json(profileView(profileWith()));
  await click("Unfollow");
  await click("Unfollow");
  expect(labels()).toContain("Follow");
});

test("nobody can follow where one side blocks the other", async () => {
  await open(
    profileView(profileWith({ relation: { ...relation, blocked: true } })),
  );
  expect(text()).toContain("They block this account.");
  expect(labels()).toEqual([]);
});

test("a request is answered on the profile", async () => {
  const requests = { ...relation, requests: true };
  await open(profileView(profileWith({ relation: requests })));
  answers[`POST ${api}/follow-requests/u2/accept`] = () =>
    new Response(null, { status: 204 });
  await click("Accept");
  expect(text()).toContain("They follow this account.");
  expect(text()).not.toContain("They ask to follow");
  expect(labels()).toEqual(["Follow"]);
});

test("one's own profile leads to Misskey's settings and to the requests", async () => {
  await open(
    profileView(
      profileWith({
        self: true,
        relation: null,
        followRequests: true,
        settingsUrl: "https://misskey.example/settings/profile",
      }),
    ),
  );
  expect(labels()).toEqual(["Follow from another account"]);
  const links = [...main().querySelectorAll("a")].map((a) => [
    a.textContent,
    a.getAttribute("href"),
  ]);
  expect(links).toContainEqual([
    "Edit it on misskey.example",
    "https://misskey.example/settings/profile",
  ]);
  expect(links).toContainEqual([
    "Somebody asks to follow this account",
    `${base}/follow-requests`,
  ]);
  const own = document.querySelector(
    'nav[aria-label="This account"] [aria-current]',
  );
  expect(own?.textContent).toBe("Profile");
  expect(own?.getAttribute("href")).toBe(`${base}/users/alice`);
});

test("one's own profile leads to one's other accounts, to follow it from there", async () => {
  const own = profileWith({ self: true, relation: null });
  await open(profileView(own));
  // Nobody asks to follow it, so there is no word of that.
  expect(text()).not.toContain("follow this account");
  const others = [...main().querySelectorAll(".sheet a")];
  expect(others.map((link) => link.getAttribute("href"))).toEqual([
    "/a/bob@localhost:3000/users/alice@misskey.example",
  ]);
  expect(others[0]?.textContent).toContain("bob@localhost:3000");
  // It is the same button as on all other profiles that follows.
  await act(async () => root.unmount());
  await open(profileView(profileWith({})));
  expect(text()).not.toContain("Follow from another account");
});

test("what strangers wrote cannot act or hide where a link leads", async () => {
  await open(
    profileView(
      profileWith({
        description: "[mikao.example](https://evil.example/x)",
        fields: [
          { name: "<img src=x>", value: "https://bob.example/me" },
          { name: "js", value: "[a](javascript:alert(1))" },
        ],
        bannerUrl: "javascript:alert(1)",
        location: "<script>",
        url: "data:text/html,x",
      }),
    ),
  );
  const profile = main().querySelector(".profile") as HTMLElement;
  const links = [...profile.querySelectorAll("a")];
  expect(links.map((a) => a.getAttribute("href"))).toEqual([
    "https://evil.example/x",
    "https://bob.example/me",
  ]);
  expect(links[0]?.textContent).toContain("(evil.example)");
  for (const link of links) expect(link.rel).toContain("noreferrer");
  expect(profile.querySelector(".banner, script")).toBeNull();
  expect(profile.querySelectorAll("img")).toHaveLength(2);
});

test("a hidden list says so, and hidden counts are not zero", async () => {
  await open(
    viewOf({
      name: "user-list",
      data: {
        profile: profileWith({ followersCount: null }),
        list: "followers",
        users: { items: [], next: null },
        hidden: true,
        first: true,
      },
    }),
  );
  expect(text()).toContain("does not let the account see this list");
  expect(text()).toContain("Followers (hidden)");
  expect(text()).toContain("Following (4)");
  expect(document.title).toBe(
    "alice@misskey.example: Followers of @bob - mikao",
  );
});

test("more users are added below, without repeating any", async () => {
  await open(
    viewOf({
      name: "user-list",
      data: {
        profile: profileWith(),
        list: "following",
        users: { items: [{ user: bobOf("", "u5"), relation }], next: "f5" },
        hidden: false,
        first: true,
      },
    }),
  );
  answers[`GET ${api}/users/u2/following?after=f5`] = json({
    items: ["u5", "u4"].map((id) => ({ user: bobOf("", id), relation: null })),
    next: null,
  });
  await click("Show more");
  const ids = [...main().querySelectorAll("[data-anchor]")].map((element) =>
    element.getAttribute("data-anchor"),
  );
  expect(ids).toEqual(["u5", "u4"]);
  expect(text()).not.toContain("Show more");
});

test("requests stay in their place once they are answered", async () => {
  history.replaceState(null, "", `${base}/follow-requests`);
  await open(
    viewOf({
      name: "follow-requests",
      data: {
        requests: {
          items: [{ user: bobOf() }, { user: bobOf("a.example", "u3") }],
          next: null,
        },
        first: true,
      },
    }),
  );
  const done = () => new Response(null, { status: 204 });
  answers[`POST ${api}/follow-requests/u3/reject`] = done;
  answers[`POST ${api}/follow-requests/u2/accept`] = done;
  await click("Reject");
  expect(asked).not.toHaveBeenCalled();
  expect(text()).toContain("Reject the request of @bob@a.example?");
  await click("Reject");
  // The dialog's button was the last one; that of the other user is left.
  expect(text()).toContain("The request was rejected.");
  await click("Accept");
  expect(text()).toContain("They follow this account now.");
  expect(main().querySelectorAll("[data-anchor]")).toHaveLength(2);
  expect(labels()).toEqual([]);
});
