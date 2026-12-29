// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import type {
  Connection,
  ManagedConnection,
  Page,
  View,
} from "../src/pagedata.gen";
import { checkConnection } from "./connection";
import { connection, managed, noAccounts, reader } from "./pages";

let root: Root;
const leave = vi.fn();
const fetched = vi.fn<typeof fetch>();

const viewOf = (page: Page, user = true): View => ({
  theme: "system",
  user: user ? reader("carol") : null,
  page,
  ...noAccounts,
});
const settings = (...connections: Connection[]) =>
  viewOf({
    name: "connection-settings",
    data: { connections, next: null, open: true, limitReached: null },
  });
const returned = (user: string) =>
  viewOf({ name: "miauth-return", data: { user } }, user !== "");

const show = (view: View) =>
  act(async () => root.render(<App view={view} leave={leave} />));

const button = (name: string) => {
  const found = [...document.querySelectorAll("main button")].find(
    (each) =>
      each.getAttribute("aria-label") === name || each.textContent === name,
  );
  if (!found) throw new Error(`no button ${name}`);
  return found as HTMLButtonElement;
};
const click = (name: string) => act(async () => button(name).click());
const names = () =>
  [...document.querySelectorAll("main .actions button")].map(
    (each) => each.textContent,
  );
const text = () => document.querySelector("main")?.textContent;
const status = () => document.querySelector("[role=status]")?.textContent;

/** What was sent to change something. */
const sent = () =>
  fetched.mock.calls
    .filter(([, init]) => init?.method !== undefined)
    .map(([url, init]) => [
      init?.method,
      url,
      init?.body ? JSON.parse(String(init.body)) : undefined,
    ]);
const refusal = (code: string, status: number) =>
  Response.json({ error: { code, message: `It is ${code}.` } }, { status });

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", fetched);
  history.replaceState(null, "", "/settings/connections");
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.body.firstElementChild as Element);
  // jsdom knows no modal dialogs.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
});

afterEach(async () => {
  for (const [url, init] of fetched.mock.calls) checkConnection(`${url}`, init);
  await act(async () => root.unmount());
  vi.resetAllMocks();
  sessionStorage.clear();
});

test.each([
  [{}, ["Check", "Disable", "Remove"]],
  [{ state: "invalid" }, ["Check", "Disable", "Remove"]],
  [{ state: "disabled", disabledBy: "owner" }, ["Enable", "Remove"]],
  [{ state: "disabled", disabledBy: "administrator" }, []],
] as [Partial<Connection>, string[]][])(
  "what %o offers",
  async (change, offered) => {
    await show(settings({ ...connection, ...change }));
    expect(names()).toEqual(offered);
    const replace = [...document.querySelectorAll("summary")].some(
      (each) => each.textContent === "Replace the access token",
    );
    expect(replace).toBe(change.disabledBy !== "administrator");
  },
);

test.each([
  [true, null, "Connect an account"],
  [true, 1, "Each user may connect 1 account here. Remove one"],
  [true, 3, "Each user may connect 3 accounts here. Remove one"],
  // Removing one would not help.
  [false, 3, "No further accounts may be connected"],
])("open: %o, limit: %o says %s", async (open, limitReached, says) => {
  await show(
    viewOf({
      name: "connection-settings",
      data: { connections: [connection], next: null, open, limitReached },
    }),
  );
  expect(text()).toContain(says);
  // Nobody is sent to a server in vain.
  expect(text()?.includes("Continue on the server")).toBe(
    open && limitReached === null,
  );
  expect(text()?.includes("Remove one")).toBe(open && limitReached !== null);
});

test("removing asks first, and tells of a key that is left", async () => {
  await show(settings(connection));
  await click("Remove");
  expect(sent()).toEqual([]);
  expect(document.querySelector("dialog")?.textContent).toContain(
    "Remove alice@misskey.example?",
  );
  expect(document.querySelector("dialog")?.textContent).toContain(
    "stays valid until you delete it there",
  );
  fetched.mockResolvedValueOnce(
    Response.json({ ...connection, keyRevoked: false }),
  );
  fetched.mockResolvedValueOnce(Response.json(settings()));
  await act(async () =>
    document
      .querySelector<HTMLButtonElement>("dialog button:last-of-type")
      ?.click(),
  );
  expect(sent()).toEqual([
    ["DELETE", "/api/v1/accounts/alice@misskey.example", undefined],
  ]);
  expect(document.querySelector(".connection")).toBeNull();
  expect(status()).toContain("is removed");
  expect(status()).toContain("may still be valid");
  const link = document.querySelector<HTMLAnchorElement>("[role=status] a");
  expect(link?.href).toBe("https://misskey.example/settings/apps");
});

test("connecting begins on the server", async () => {
  await show(settings());
  const input = document.querySelector("[name=server]") as HTMLInputElement;
  input.value = "misskey.example";
  const url = "https://misskey.example/miauth/x";
  fetched.mockResolvedValueOnce(Response.json({ keyEnd: "revocable" }));
  fetched.mockResolvedValueOnce(Response.json({ url }));
  await click("Continue on the server");
  const server = "misskey.example";
  expect(sent()).toEqual([
    ["POST", "/api/v1/me/connections/server", { server }],
    ["POST", "/api/v1/me/miauth", { server }],
  ]);
  expect(leave).toHaveBeenCalledWith(url);
});

test.each([
  ["stays", "stays valid until you delete it"],
  ["unsure", "may stay valid until you delete it"],
])("before connecting, one learns that a token %s", async (keyEnd, says) => {
  const dialog = () => document.querySelector("dialog");
  const confirm = (name: string) =>
    act(async () =>
      [...(dialog()?.querySelectorAll("button") ?? [])]
        .find((each) => each.textContent === name)
        ?.click(),
    );
  await show(settings());
  const server = "misskey.example";
  const asks = ["POST", "/api/v1/me/connections/server", { server }];
  for (const input of document.querySelectorAll("[name=server]")) {
    (input as HTMLInputElement).value = server;
  }
  (document.querySelector("[name=key]") as HTMLInputElement).value = "k3y";

  // Nothing happens to who reads it and thinks better of it.
  fetched.mockResolvedValueOnce(Response.json({ keyEnd }));
  await click("Connect");
  expect(dialog()?.textContent).toContain(says);
  await confirm("Cancel");
  expect(dialog()).toBeNull();
  expect(sent()).toEqual([asks]);

  fetched.mockResolvedValueOnce(Response.json({ keyEnd }));
  await click("Connect");
  fetched.mockResolvedValueOnce(Response.json(connection));
  fetched.mockResolvedValueOnce(Response.json(settings(connection)));
  await confirm("Connect");
  expect(sent().slice(1)).toEqual([
    asks,
    ["POST", "/api/v1/me/connections", { server, key: "k3y" }],
  ]);
  expect(status()).toContain("is connected");

  fetched.mockClear();
  const url = "https://misskey.example/miauth/x";
  fetched.mockResolvedValueOnce(Response.json({ keyEnd }));
  await click("Continue on the server");
  expect(leave).not.toHaveBeenCalled();
  fetched.mockResolvedValueOnce(Response.json({ url }));
  await confirm("Continue on the server");
  expect(leave).toHaveBeenCalledWith(url);
});

const back = "/settings/connections/miauth";

test("coming back changes nothing until the reader says so", async () => {
  history.replaceState(null, "", `${back}?session=s3cret`);
  await show(returned("carol"));
  expect(location.pathname + location.search).toBe(back);
  expect(text()).toContain("carol");
  expect(document.body.innerHTML).not.toContain("s3cret");
  expect(fetched).not.toHaveBeenCalled();

  fetched.mockResolvedValueOnce(
    Response.json({ ...connection, oldKeyRevoked: true }),
  );
  fetched.mockResolvedValueOnce(Response.json(returned("carol")));
  await click("Connect the account");
  expect(sent()).toEqual([
    ["POST", "/api/v1/me/miauth/complete", { session: "s3cret" }],
  ]);
  // The header is loaded anew, without the session.
  expect(fetched.mock.calls[1]?.[0]).toBe(`/api/v1/pages${back}`);
  expect(document.querySelector("h1")?.textContent).toContain("is connected");
  expect(sessionStorage.length).toBe(0);
});

test("the session outlives a login, but not a refusal", async () => {
  history.replaceState(null, "", `${back}?session=s3cret`);
  await show(returned(""));
  const login = document.querySelector<HTMLAnchorElement>("main a");
  expect(login?.getAttribute("href")).toBe(`/login?next=${back}`);
  await act(async () => root.unmount());

  root = createRoot(document.body.firstElementChild as Element);
  await show(returned("carol"));
  fetched.mockResolvedValueOnce(refusal("not_logged_in", 401));
  await click("Connect the account");
  expect(leave).toHaveBeenCalledWith(new URL(back, location.href).href);
  expect(sessionStorage.length).toBe(1);

  fetched.mockResolvedValueOnce(refusal("already_connected", 409));
  fetched.mockResolvedValueOnce(Response.json(returned("carol")));
  await click("Connect the account");
  expect(document.querySelector("[role=alert]")?.textContent).toBe(
    "It is already_connected.",
  );
  expect(document.querySelector("main button")).toBeNull();
  expect(sessionStorage.length).toBe(0);
});

test("coming back without a session", async () => {
  history.replaceState(null, "", back);
  await show(returned("carol"));
  expect(text()).toContain("nothing to connect");
  expect(document.querySelector("main button")).toBeNull();
});

test("coming back from a Mastodon server", async () => {
  const query = "?app=a1&code=c0de&state=st4te";
  sessionStorage.setItem("mikao:miauth", "of another server");
  history.replaceState(null, "", back + query);
  await show(returned(""));
  expect(location.pathname + location.search).toBe(back);
  await act(async () => root.unmount());

  // It outlives a login.
  root = createRoot(document.body.firstElementChild as Element);
  await show(returned("carol"));
  expect(document.body.innerHTML).not.toContain("c0de");
  expect(fetched).not.toHaveBeenCalled();
  fetched.mockResolvedValueOnce(
    Response.json({
      ...connection,
      software: "mastodon",
      oldKeyRevoked: false,
    }),
  );
  fetched.mockResolvedValueOnce(Response.json(returned("carol")));
  await click("Connect the account");
  expect(sent()).toEqual([
    [
      "POST",
      "/api/v1/me/oauth/complete",
      { app: "a1", state: "st4te", code: "c0de" },
    ],
  ]);
  expect(document.querySelector(".problem a")?.getAttribute("href")).toBe(
    "https://misskey.example/oauth/authorized_applications",
  );
  expect(sessionStorage.length).toBe(0);
});

test("a refusal on the server", async () => {
  sessionStorage.setItem("mikao:oauth", "?app=a1&code=c0de&state=st4te");
  history.replaceState(
    null,
    "",
    `${back}?app=a1&error=access_denied&error_description=Evil+text&state=x`,
  );
  await show(returned("carol"));
  expect(location.search).toBe("");
  expect(text()).toContain("You have not approved mikao");
  expect(text()).not.toContain("Evil");
  expect(document.querySelector("main button")).toBeNull();
  expect(sessionStorage.length).toBe(0);
});

test("no access token can be entered for a Mastodon server", async () => {
  await show(settings({ ...connection, software: "mastodon" }));
  expect(text()).toContain("Approve mikao again");
  expect(text()).not.toContain("another access token of this account");
});

test("a token of before leads to a new approval", async () => {
  const ofMastodon: Connection = {
    ...connection,
    software: "mastodon",
    permissions: {
      granted: ["read:account"],
      missing: ["read:notifications", "write:notifications", "write:following"],
      unknown: [],
    },
  };
  const isOpen = () =>
    document.querySelector<HTMLDetailsElement>(".connection details")?.open;
  await show(settings(ofMastodon));
  expect(text()).toContain("see notifications");
  expect(text()).toContain("follow, unfollow and answer follow requests");
  expect(text()).toContain("The connection stays as it is");
  expect(text()).toContain("write access to posts");
  expect(isOpen()).toBe(true);

  // It does not work as before then.
  await act(async () => root.unmount());
  root = createRoot(document.body.firstElementChild as Element);
  await show(settings({ ...ofMastodon, state: "invalid" }));
  expect(text()).toContain("see notifications");
  expect(text()).not.toContain("works as before");

  // A key that somebody has pasted lacks what they chose.
  await act(async () => root.unmount());
  root = createRoot(document.body.firstElementChild as Element);
  await show(settings({ ...ofMastodon, software: "misskey" }));
  expect(text()).toContain("follow and unfollow (write:following)");
  expect(text()).not.toContain("The connection stays as it is");
  expect(isOpen()).toBe(false);
});

test("what administrators can do to the connections of others", async () => {
  const view = (...connections: ManagedConnection[]) =>
    viewOf({
      name: "admin-connections",
      data: { owner: null, connections, next: null },
    });
  await show(
    view(
      managed,
      { ...managed, id: "2", state: "disabled", disabledBy: "owner" },
      { ...managed, id: "3", state: "disabled", disabledBy: "administrator" },
      { ...managed, id: "4", own: true },
    ),
  );
  const rows = [...document.querySelectorAll("tbody tr")];
  expect(
    rows.map((row) =>
      [...row.querySelectorAll("button")].map((each) => each.textContent),
    ),
  ).toEqual([
    ["Disable", "Remove"],
    ["Disable", "Remove"],
    ["Enable", "Remove"],
    [],
  ]);

  fetched.mockResolvedValueOnce(refusal("not_found", 404));
  await act(async () => rows[0]?.querySelector("button")?.click());
  expect(sent()).toEqual([
    ["POST", "/api/v1/admin/connections/1/disable", undefined],
  ]);
  expect(rows[0]?.querySelector("[role=alert]")?.textContent).toBe(
    "It is not_found.",
  );

  await act(async () => rows[0]?.querySelectorAll("button")[1]?.click());
  fetched.mockResolvedValueOnce(
    Response.json({ ...connection, keyRevoked: false }),
  );
  fetched.mockResolvedValueOnce(Response.json(view()));
  await act(async () =>
    document
      .querySelector<HTMLButtonElement>("dialog button:last-of-type")
      ?.click(),
  );
  // It is not for the administrator to revoke it.
  expect(status()).toContain("carol can revoke it");
});
