// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import type { Page, View } from "../src/pagedata.gen";
import { accounts, noAccounts, reader } from "./pages";

const viewOf = (name: Page["name"]): View => ({
  theme: "system",
  user: null,
  page: { name, data: {} } as Page,
  ...noAccounts,
});

let root: Root;
const leave = vi.fn();
const fetched = vi.fn<typeof fetch>();

beforeEach(async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", fetched);
  vi.stubGlobal("scrollTo", vi.fn());
  history.replaceState(null, "", "/missing");
  document.head.innerHTML = '<link rel="canonical" href="https://a.example/">';
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () =>
    root.render(<App view={viewOf("not-found")} leave={leave} />),
  );
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.resetAllMocks();
});

const heading = () => document.querySelector("h1")?.textContent;

const click = (init: MouseEventInit = {}) =>
  act(async () => {
    const link = document.querySelector("main a");
    // jsdom cannot load documents, which it would try after this.
    addEventListener("click", (event) => event.preventDefault(), {
      once: true,
    });
    link?.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true, ...init }),
    );
  });

test("a link shows the next page in place", async () => {
  expect(document.title).toBe("Page not found - mikao");
  fetched.mockResolvedValue(Response.json(viewOf("front")));
  await click();

  expect(fetched.mock.calls[0]?.[0]).toBe("/api/v1/pages/");
  expect(location.pathname).toBe("/");
  expect(heading()).toContain("side by side");
  expect(document.title).toContain("mikao - ");
  expect(document.querySelector("meta[name=description]")).not.toBeNull();
  expect(document.querySelector("link[rel=canonical]")).toBeNull();
  expect(document.activeElement?.tagName).toBe("MAIN");
  expect(leave).not.toHaveBeenCalled();
});

test("going back shows the earlier page", async () => {
  fetched.mockResolvedValueOnce(Response.json(viewOf("front")));
  await click();
  fetched.mockResolvedValueOnce(
    Response.json(viewOf("not-found"), { status: 404 }),
  );
  await act(async () => {
    const popped = new Promise((done) =>
      addEventListener("popstate", done, { once: true }),
    );
    history.back();
    await popped;
  });

  expect(fetched.mock.calls[1]?.[0]).toBe("/api/v1/pages/missing");
  expect(heading()).toBe("Page not found");
  expect(document.querySelector("meta[name=description]")).toBeNull();
});

test("only the last of several navigations counts", async () => {
  const answers: ((response: Response) => void)[] = [];
  fetched.mockImplementation(() => new Promise((done) => answers.push(done)));
  await click();
  await click();
  expect(fetched.mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
  await act(async () => {
    answers[1]?.(Response.json(viewOf("front")));
    answers[0]?.(Response.json(viewOf("server-error")));
  });
  expect(heading()).toContain("side by side");
});

test.each([
  ["the network fails", () => Promise.reject(new TypeError("offline"))],
  ["the answer is not JSON", async () => new Response("bad gateway")],
  [
    "the reader has to log in",
    async () =>
      Response.json({ error: { code: "not_logged_in" } }, { status: 401 }),
  ],
  [
    "the page is unknown",
    async () => Response.json({ theme: "system", page: { name: "new" } }),
  ],
])("the browser loads the document if %s", async (_, answer) => {
  fetched.mockImplementation(answer);
  await click();
  expect(leave).toHaveBeenCalledWith(new URL("/", location.href).href);
  expect(location.pathname).toBe("/missing");
});

test("what was typed on a page is gone on the next", async () => {
  const login = {
    ...viewOf("login"),
    page: { name: "login", data: { next: "/" } },
  };
  const name = () => document.querySelector<HTMLInputElement>("[name=name]");
  // Both have the same component.
  for (const typed of ["alice", "bob"]) {
    fetched.mockResolvedValueOnce(Response.json(login));
    await act(async () =>
      document
        .querySelector<HTMLAnchorElement>('header a[href="/login"]')
        ?.click(),
    );
    expect(name()?.value).toBe("");
    (name() as HTMLInputElement).value = typed;
  }
});

test("the header follows the view", async () => {
  const header = () => document.querySelector("header")?.textContent;
  expect(header()).toContain("Log in");
  const user = reader("alice");
  fetched.mockResolvedValue(Response.json({ ...viewOf("start"), user }));
  await click();
  expect(header()).toContain("alice");
  expect(header()).not.toContain("Log in");
});

test("clicks that open a tab are left to the browser", async () => {
  await click({ ctrlKey: true });
  await click({ button: 1 });
  expect(fetched).not.toHaveBeenCalled();
});

test("the theme applies at once and is kept in a cookie", async () => {
  const dark = document.querySelector(
    "[name=theme][value=dark]",
  ) as HTMLInputElement;
  await act(async () => dark.click());
  expect(dark.checked).toBe(true);
  expect(document.documentElement.dataset.theme).toBe("dark");
  expect(document.cookie).toContain("theme=dark");
});

test("the header shows the account of the page, and so does the tab", async () => {
  const [alice, bob] = accounts;
  const viewFor = (account: typeof alice): View => ({
    ...viewOf("front"),
    user: reader("alice"),
    page: {
      name: "timeline",
      data: {
        name: "home",
        notes: { items: [], next: null, newer: null },
        first: true,
      },
    },
    account: account ?? null,
    accounts,
  });
  fetched.mockResolvedValueOnce(Response.json(viewFor(alice)));
  await click();
  const summary = () => document.querySelector("header .who")?.textContent;
  expect(summary()).toContain("alice@misskey.example");
  expect(document.title).toBe("alice@misskey.example: Home - mikao");
  // Each account has a colour of its own.
  const hue = () =>
    /hue-\d/.exec(document.querySelector(".frame")?.className ?? "")?.[0];
  expect(hue()).toBe("hue-0");

  const linksIn = (navigation: string) => [
    ...document.querySelectorAll(`nav[aria-label="${navigation}"] a`),
  ];
  const paths = (navigation: string) =>
    linksIn(navigation).map((link) => link.getAttribute("href"));
  const base = "/a/alice@misskey.example";
  expect(paths("This account")).toEqual(
    ["home", "notifications", "scheduled", "users/alice", "compose"].map(
      (name) => `${base}/${name}`,
    ),
  );
  expect(paths("Timelines")).toEqual(
    ["home", "local", "social", "global"].map((name) => `${base}/${name}`),
  );
  for (const navigation of ["This account", "Timelines"]) {
    expect(linksIn(navigation)[0]?.getAttribute("aria-current")).toBe("page");
  }

  const links = linksIn("Accounts");
  expect(links.map((link) => link.getAttribute("href"))).toEqual([
    "/a/alice@misskey.example/home",
    "/a/bob@localhost:3000/home",
    "/a/bob@localhost:3000/scheduled",
    "/settings/connections",
  ]);
  expect(links.map((link) => link.getAttribute("aria-current"))).toEqual([
    "true",
    null,
    null,
    null,
  ]);
  expect(links[1]?.textContent).toContain("needs a new key");

  // Nothing of one account stays for the next.
  const heading = document.querySelector("h1");
  fetched.mockResolvedValueOnce(Response.json(viewFor(bob)));
  await act(async () => (links[1] as HTMLElement).click());
  expect(location.pathname).toBe("/a/bob@localhost:3000/home");
  expect(summary()).toContain("bob@localhost:3000");
  expect(hue()).toBe("hue-1");
  expect(document.querySelector("h1")).not.toBe(heading);
  // Nothing of an account works that cannot be used.
  expect(linksIn("This account")).toEqual([]);
});
