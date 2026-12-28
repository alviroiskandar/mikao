// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import type { Page, View } from "../src/pagedata.gen";
import { render } from "../src/renderer/render";
import { noAccounts, pages, reader } from "./pages";

let root: Root;
const leave = vi.fn();
const fetched = vi.fn<typeof fetch>();

const viewOf = (name: Page["name"]): View => ({
  theme: "system",
  user: name === "login" ? null : reader("alice"),
  page: pages.find((page) => page.name === name) as Page,
  ...noAccounts,
});

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", fetched);
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.body.firstElementChild as Element);
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.resetAllMocks();
});

const show = (name: Page["name"]) =>
  act(async () => root.render(<App view={viewOf(name)} leave={leave} />));

const refusal = (status: number, code: string, message: string) =>
  Response.json({ error: { code, message } }, { status });

const alerts = () =>
  [...document.querySelectorAll("[role=alert]")].map((e) => e.textContent);

const click = (text: string) =>
  act(async () => {
    const buttons = [...document.querySelectorAll("button")];
    buttons.find((button) => button.textContent === text)?.click();
  });

function fill(values: Record<string, string>) {
  for (const [name, value] of Object.entries(values)) {
    const input = document.querySelector<HTMLInputElement>(`[name=${name}]`);
    if (input) input.value = value;
  }
}

test("logging in leads to the page that was asked for", async () => {
  await show("login");
  fill({ name: "alice", password: "secret" });
  fetched.mockResolvedValue(new Response(null, { status: 204 }));
  await click("Log in");
  expect(fetched).toHaveBeenCalledExactlyOnceWith("/api/v1/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: '{"name":"alice","password":"secret"}',
  });
  expect(leave).toHaveBeenCalledExactlyOnceWith("/");
});

test.each([
  [
    "the message of mikao",
    async () => refusal(403, "wrong_login", "Wrong name or password."),
    "Wrong name or password.",
  ],
  [
    "an answer that is not mikao's",
    async () => new Response("<html>", { status: 502 }),
    "mikao answered 502.",
  ],
  [
    "a lost connection",
    () => Promise.reject(new TypeError("offline")),
    "mikao cannot be reached.",
  ],
])("a failed login shows %s", async (_, answer, message) => {
  await show("login");
  fill({ name: "alice", password: "secret" });
  fetched.mockImplementation(answer);
  await click("Log in");
  expect(alerts()).toEqual([message]);
  expect(leave).not.toHaveBeenCalled();

  fetched.mockResolvedValue(new Response(null, { status: 204 }));
  await click("Log in");
  expect(alerts()).toEqual([]);
});

test("a form is sent once at a time", async () => {
  await show("login");
  fill({ name: "alice", password: "secret" });
  fetched.mockReturnValue(new Promise(() => {}));
  await click("Log in");
  await click("Log in");
  expect(fetched).toHaveBeenCalledOnce();
});

test("a password cannot get into the URL before the script runs", () => {
  for (const name of ["login", "account-settings"] as const) {
    document.body.innerHTML = render(viewOf(name)).html;
    const forms = [...document.querySelectorAll("form")];
    expect(forms).not.toEqual([]);
    for (const form of forms) {
      expect(form.method).toBe("post");
      expect(form.querySelector("button")?.disabled).toBe(true);
    }
  }
});

test("the login warns of a connection on which it cannot work", async () => {
  vi.stubGlobal("isSecureContext", false);
  await show("login");
  vi.stubGlobal("isSecureContext", undefined);
  expect(alerts()[0]).toContain("HTTPS");
});

test("differing new passwords are not sent", async () => {
  await show("account-settings");
  fill({ current: "a", password: "b", repeated: "c" });
  await click("Change password");
  expect(alerts()).toEqual(["The new passwords differ."]);
  expect(fetched).not.toHaveBeenCalled();
});

test("ending a session shows those that are left", async () => {
  await show("account-settings");
  expect(document.querySelectorAll(".sessions li")).toHaveLength(2);
  const view = viewOf("account-settings");
  if (view.page.name !== "account-settings") throw new Error("another page");
  const sessions = view.page.data.sessions.slice(0, 1);
  fetched.mockResolvedValueOnce(new Response(null, { status: 204 }));
  fetched.mockResolvedValueOnce(
    Response.json({
      ...view,
      page: { ...view.page, data: { ...view.page.data, sessions } },
    }),
  );
  await click("End");
  expect(fetched.mock.calls[0]).toEqual([
    "/api/v1/me/sessions/2",
    { method: "DELETE" },
  ]);
  expect(document.querySelectorAll(".sessions li")).toHaveLength(1);
});

test("an action after the end of the session leads to the login", async () => {
  await show("account-settings");
  fetched.mockResolvedValue(refusal(401, "not_logged_in", "Not logged in."));
  await click("End all other sessions");
  expect(leave).toHaveBeenCalledExactlyOnceWith(location.href);
  expect(alerts()).toEqual([]);
});

test("logging out loads the front page", async () => {
  await show("start");
  fetched.mockResolvedValue(new Response(null, { status: 204 }));
  await click("Log out");
  expect(fetched.mock.calls[0]?.[0]).toBe("/api/v1/logout");
  expect(leave).toHaveBeenCalledExactlyOnceWith("/");
});
