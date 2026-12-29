import { type Browser, expect, type Page } from "@playwright/test";

import { addUser, type Role } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";

async function logIn(page: Page, name: string, secret = password) {
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Password").fill(secret);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await expect(page.getByRole("banner")).toContainText(name);
}

/** Creates somebody with this role and logs in as them. */
async function logInAs(page: Page, role: Role) {
  const name = addUser(password, role);
  await page.goto("/login");
  await logIn(page, name);
  return name;
}

/** A second browser, for the user who is administered. */
async function another(browser: Browser, baseURL: string | undefined) {
  const context = await browser.newContext({ baseURL: baseURL ?? "" });
  return context.newPage();
}

// All tests share the database, so a user may be on any page of the list.
const showUser = async (page: Page, name: string) => {
  const before = name.slice(0, -1);
  await page.goto(`/admin/users?after=${before}`);
  // The header names the reader, who may be the same.
  const list = page.getByRole("main");
  await list.getByRole("link", { name, exact: true }).click();
  await expect(page.locator("h1")).toHaveText(name);
};

const button = (page: Page, name: string) =>
  page.getByRole("button", { name, exact: true });

/** Presses a button and confirms the question it asks. */
async function confirm(page: Page, name: string) {
  await button(page, name).click();
  const dialog = page.getByRole("alertdialog");
  await dialog.getByRole("button", { name, exact: true }).click();
  await expect(dialog).toBeHidden();
}

const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

test("an admin creates, resets, disables and deletes a user", async ({
  page,
  browser,
  baseURL,
  problems,
}) => {
  await logInAs(page, "admin");
  await openMenu(page);
  await page.getByRole("link", { name: "Administration" }).click();
  await expect(page).toHaveTitle("Users - mikao");
  const sections = page.getByRole("navigation", { name: "Administration" });
  await expect(sections.getByRole("link")).toHaveText(["Users", "Connections"]);

  await page.getByRole("link", { name: "New user" }).click();
  await expect(page.getByLabel("Role").locator("option")).toHaveText(["user"]);
  const name = `n${crypto.randomUUID().slice(0, 8)}`;
  await page.getByLabel("Name").fill("not a name");
  await button(page, "Create user").click();
  await expect(page.getByRole("alert")).toContainText("1 to 32 letters");
  await page.getByLabel("Name").fill(name);
  await button(page, "Create user").click();
  const first = await page.locator(".secret").innerText();
  await page.getByRole("link", { name: `Go to ${name}` }).click();
  await expect(page).toHaveTitle(`${name} - mikao`);
  expect(await page.content()).not.toContain(first);
  await page.goBack();
  await expect(page).toHaveTitle("New user - mikao");
  expect(await page.content()).not.toContain(first);
  await page.goForward();
  await expect(page).toHaveTitle(`${name} - mikao`);
  // An admin gives nobody another role.
  await expect(button(page, "Change role")).toHaveCount(0);

  const theirs = await another(browser, baseURL);
  await theirs.goto("/login");
  await logIn(theirs, name, first);

  await confirm(page, "Reset password");
  const second = await page.locator(".secret").innerText();
  expect(second).not.toBe(first);
  await theirs.goto("/settings/account");
  await expect(theirs).toHaveTitle("Log in - mikao");
  await logIn(theirs, name, second);

  // Leaving for another document and coming back shows it no more.
  await page.goto("/login");
  await page.goBack();
  await expect(page.locator("h1")).toHaveText(name);
  await expect(page.locator(".secret")).toHaveCount(0);

  await confirm(page, "Disable");
  await expect(button(page, "Enable")).toBeVisible();
  await theirs.goto("/settings/account");
  await expect(theirs).toHaveTitle("Log in - mikao");
  await button(page, "Enable").click();
  await expect(button(page, "Disable")).toBeVisible();
  await logIn(theirs, name, second);

  await page.getByLabel("New name").fill(`${name}.x`);
  await button(page, "Rename").click();
  await expect(page.locator("h1")).toHaveText(`${name}.x`);

  await confirm(page, "Delete");
  await expect(page).toHaveTitle("Users - mikao");
  await page.goto(`/admin/users?after=${name}`);
  await expect(page.getByRole("main")).not.toContainText(`${name}.x`);
  await theirs.context().close();
  expect(serious(problems)).toEqual([]);
});

test("the question before a deletion works with the keyboard", async ({
  page,
}) => {
  const name = addUser(password);
  await logInAs(page, "admin");
  await showUser(page, name);
  const open = button(page, "Delete");
  await open.press("Enter");
  const dialog = page.getByRole("alertdialog", {
    name: `Delete ${name} for good?`,
  });
  await expect(dialog).toHaveAccessibleDescription(/cannot be undone/);
  const cancel = dialog.getByRole("button", { name: "Cancel" });
  await expect(cancel).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(open).toBeFocused();
  await open.press("Enter");
  await cancel.press("Enter");
  await expect(dialog).toBeHidden();
  await page.reload();
  await expect(page.locator("h1")).toHaveText(name);
});

test("a superadmin changes a role and reads the audit log", async ({
  page,
  problems,
}) => {
  const name = addUser(password);
  const reader = await logInAs(page, "superadmin");
  await showUser(page, name);
  await page.getByLabel("New role").selectOption("admin");
  await confirm(page, "Change role");
  await expect(page.locator("dd").first()).toHaveText("admin");

  await page
    .getByRole("navigation", { name: "Administration" })
    .getByRole("link", { name: "Audit log" })
    .click();
  await expect(page).toHaveTitle("Audit log - mikao");
  const entry = page
    .getByRole("row")
    .filter({ hasText: name })
    .filter({ hasText: "user: change role" });
  await expect(entry).toContainText(reader);
  await expect(entry).toContainText("from: user, to: admin");
  expect(serious(problems)).toEqual([]);
});

test("the audit log goes on to older entries", async ({ page }) => {
  const name = addUser(password);
  await logInAs(page, "superadmin");
  await showUser(page, name);
  // More than fit on a page.
  const api = `/api/v1${new URL(page.url()).pathname}/name`;
  for (let i = 0; i < 51; i++) {
    const answer = await page.request.put(api, {
      data: { name: `${name}.${i}` },
    });
    expect(answer.ok()).toBe(true);
  }
  await page.goto("/admin/audit");
  await expect(page.getByRole("row")).toHaveCount(51);
  await expect(page.getByRole("link", { name: "First page" })).toHaveCount(0);
  await page.getByRole("link", { name: "Next page" }).click();
  await expect(page.getByRole("main")).toContainText(`to: ${name}.0`);
  await page.getByRole("link", { name: "First page" }).click();
  await expect(page).toHaveURL(/\/admin\/audit$/);
});

test("superadmins who demote themselves are logged out", async ({ page }) => {
  addUser(password, "superadmin"); // So that the other is not the last.
  const name = await logInAs(page, "superadmin");
  await showUser(page, name);
  await expect(button(page, "Reset password")).toHaveCount(0);
  await button(page, "Change role").click();
  await expect(page.getByRole("alertdialog")).toContainText(
    "You will be logged out",
  );
  await button(page, "Cancel").click();
  await page.getByLabel("New role").selectOption("user");
  await confirm(page, "Change role");
  await expect(page.locator("h1")).toContainText("side by side");
  await expect(page.getByRole("banner")).not.toContainText(name);

  await page.goto("/login");
  await logIn(page, name);
  await expect(page.getByRole("banner")).not.toContainText("Administration");
  await page.goto("/admin/users");
  await expect(page).toHaveTitle("Page not found - mikao");
});
