// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import type { AdminUser, Page, Reader, View } from "../src/pagedata.gen";
import { noAccounts, pages, reader } from "./pages";

let root: Root;
const leave = vi.fn();
const fetched = vi.fn<typeof fetch>();
const superadmin = reader("root", "users", "audit");

const viewOf = (page: Page, user: Reader = superadmin): View => ({
  theme: "system",
  user,
  page,
  ...noAccounts,
});

const example = <N extends Page["name"]>(name: N) =>
  pages.find((page) => page.name === name) as Extract<Page, { name: N }>;

const userPage = (changes: Partial<AdminUser> = {}): Page => ({
  name: "admin-user",
  data: { ...example("admin-user").data, ...changes },
});

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", fetched);
  vi.stubGlobal("scrollTo", vi.fn());
  // jsdom has the element but not its methods.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.body.firstElementChild as Element);
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.resetAllMocks();
});

const show = (page: Page, user?: Reader) =>
  act(async () => root.render(<App view={viewOf(page, user)} leave={leave} />));

const text = () => document.querySelector("main")?.textContent;
const dialog = () => document.querySelector("dialog");
const requests = () =>
  fetched.mock.calls.map(([url, init]) => `${init?.method ?? "GET"} ${url}`);
const done = () => new Response(null, { status: 204 });

/** Clicks a button or link by its text, within the dialog if one is open. */
const click = (label: string) =>
  act(async () => {
    const all = (dialog() ?? document).querySelectorAll<HTMLElement>(
      "button, a",
    );
    const found = [...all].find((element) => element.textContent === label);
    if (!found) throw new Error(`nothing says ${label}`);
    found.click();
  });

test("only administrators find the administration in the header", async () => {
  const links = () =>
    [...document.querySelectorAll("header a")].map((a) =>
      a.getAttribute("href"),
    );
  await show(example("start"), reader("alice"));
  expect(links()).toContain("/settings/account");
  expect(links().filter((link) => link?.startsWith("/admin"))).toEqual([]);
  await act(async () => root.unmount());
  root = createRoot(document.getElementById("root") as Element);
  await show(example("start"), reader("ann", "users"));
  expect(links()).toContain("/admin/users");
});

test("the frame leads to the parts the reader may use", async () => {
  await show(example("admin-audit"));
  const links = [
    ...document.querySelectorAll("nav[aria-label=Administration] a"),
  ];
  expect(
    links.map((a) => [a.getAttribute("href"), a.getAttribute("aria-current")]),
  ).toEqual([
    ["/admin/users", null],
    ["/admin/audit", "page"],
  ]);
});

test("the next page of a list begins after any name", async () => {
  await show({
    name: "admin-users",
    data: { users: { items: [], next: "a&b" }, first: false },
  });
  const links = [...document.querySelectorAll(".pager a")];
  expect(links.map((a) => a.getAttribute("href"))).toEqual([
    "/admin/users",
    "/admin/users?after=a%26b",
  ]);
});

const created = {
  id: "7",
  name: "dave",
  role: "user",
  disabled: false,
  createdAt: "2026-12-28T08:00:00Z",
  password: "MADEUPPASSWORD",
};

async function createUser() {
  await show(example("admin-new-user"));
  const name = document.querySelector<HTMLInputElement>("[name=name]");
  if (name) name.value = "dave";
  fetched.mockResolvedValueOnce(Response.json(created, { status: 201 }));
  await click("Create user");
}

test("a new user's password is shown, and gone after leaving", async () => {
  await createUser();
  expect(requests()).toEqual(["POST /api/v1/admin/users"]);
  expect(fetched.mock.calls[0]?.[1]?.body).toBe(
    '{"name":"dave","role":"user"}',
  );
  expect(text()).toContain("MADEUPPASSWORD");
  expect(document.activeElement?.textContent).toContain("dave is created");

  // Even if the next page has the same component.
  fetched.mockResolvedValueOnce(
    Response.json(viewOf(example("admin-new-user"))),
  );
  await click("Go to dave");
  expect(text()).not.toContain("MADEUPPASSWORD");
  expect(document.querySelector("form")).not.toBeNull();
});

test("no copy of the page keeps the password", async () => {
  await createUser();
  // Without act, which would hide that React puts the change off.
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", false);
  dispatchEvent(new Event("pagehide"));
  expect(text()).not.toContain("MADEUPPASSWORD");
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
});

test("nothing happens until the question is answered", async () => {
  await show(userPage());
  await click("Delete");
  expect(dialog()?.open).toBe(true);
  expect(dialog()?.textContent).toContain("Delete carol for good?");
  for (const attribute of ["aria-labelledby", "aria-describedby"]) {
    const id = dialog()?.getAttribute(attribute) ?? "";
    expect(document.getElementById(id)?.textContent).not.toBe("");
  }
  // The browser gives the first button the focus.
  expect(dialog()?.querySelector("button")?.textContent).toBe("Cancel");
  await click("Cancel");
  expect(dialog()).toBeNull();
  expect(fetched).not.toHaveBeenCalled();
});

test("a refusal shows in the dialog", async () => {
  await show(userPage());
  await click("Disable");
  const message = "This is the last enabled superadmin.";
  fetched.mockResolvedValueOnce(
    Response.json(
      { error: { code: "last_superadmin", message } },
      { status: 409 },
    ),
  );
  await click("Disable");
  expect(dialog()?.querySelector("[role=alert]")?.textContent).toBe(message);
  await click("Cancel");
  await click("Disable");
  expect(dialog()?.querySelector("[role=alert]")).toBeNull();
});

test("tokens that may outlive a deleted user are shown", async () => {
  await show(userPage());
  fetched.mockResolvedValueOnce(
    Response.json({ unrevokedAccounts: ["a@one.example"] }),
  );
  await click("Delete");
  await click("Delete");
  expect(dialog()).toBeNull();
  expect(text()).toContain("carol is deleted");
  expect(text()).toContain("a@one.example");
  expect(text()).not.toContain("Rename");
  expect(leave).not.toHaveBeenCalled();
});

test("a deleted user's page gives way to the list", async () => {
  await show(userPage());
  await click("Delete");
  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(Response.json(viewOf(example("admin-users"))));
  await click("Delete");
  expect(requests()).toEqual([
    "DELETE /api/v1/admin/users/1",
    "GET /api/v1/pages/admin/users",
  ]);
  expect(text()).toContain("New user");
  expect(leave).not.toHaveBeenCalled();
});

test("the role that was chosen is sent", async () => {
  await show(userPage());
  const select = document.querySelector("main select") as HTMLSelectElement;
  await act(async () => {
    select.value = "superadmin";
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
  await click("Change role");
  expect(dialog()?.textContent).toContain("becomes superadmin");
  fetched.mockResolvedValueOnce(Response.json(created));
  fetched.mockResolvedValueOnce(
    Response.json(viewOf(userPage({ roles: ["user", "admin"] }))),
  );
  await click("Change role");
  expect(fetched.mock.calls[0]?.[1]?.body).toBe('{"role":"superadmin"}');
  expect(select.value).toBe("user");
});

test.each(["Disable", "Delete", "Change role"])(
  "%s on oneself ends in a new document",
  async (action) => {
    await show(userPage({ self: true, resetPassword: false }));
    expect(text()).not.toContain("Reset password");
    await click(action);
    expect(dialog()?.textContent).toContain("You will be logged out.");
    fetched.mockImplementation(async () => done());
    await click(action);
    expect(leave).toHaveBeenCalledExactlyOnceWith("/");
    expect(fetched).toHaveBeenCalledOnce();
  },
);

test("what was shown for one user is not shown for the next", async () => {
  await show(userPage());
  await click("Reset password");
  fetched.mockResolvedValueOnce(Response.json(created));
  await click("Reset password");
  expect(requests()).toEqual(["POST /api/v1/admin/users/1/reset-password"]);
  expect(text()).toContain("MADEUPPASSWORD");

  // Reloading the page keeps it.
  const { user } = example("admin-user").data;
  const next = { ...user, name: "erin", disabled: true };
  fetched.mockResolvedValueOnce(done());
  const renamed = { ...user, name: "caroline", disabled: true };
  fetched.mockResolvedValueOnce(
    Response.json(viewOf(userPage({ user: renamed }))),
  );
  await click("Disable");
  await click("Disable");
  expect(text()).toContain("MADEUPPASSWORD");
  expect(text()).toContain("Enable");
  // With the name that works together with it.
  expect(text()).toContain("The new password of caroline:");

  fetched.mockResolvedValueOnce(
    Response.json(viewOf(userPage({ user: next }))),
  );
  await click("users");
  expect(text()).toContain("erin");
  expect(text()).not.toContain("MADEUPPASSWORD");
  expect(
    document.querySelector<HTMLInputElement>("main [name=name]")?.value,
  ).toBe("erin");
});
