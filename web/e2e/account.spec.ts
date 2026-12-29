import { expect, type Page } from "@playwright/test";

import { addUser } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";
const other = "another long enough password";

async function logIn(page: Page, name: string, secret: string) {
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Password").fill(secret);
  // Enabled once the script runs, which Playwright waits for.
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
}

const path = (page: Page) => {
  const url = new URL(page.url());
  return url.pathname + url.search;
};

/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

test("login, the start page and logout", async ({
  page,
  context,
  problems,
}) => {
  const name = addUser(password);
  await page.goto("/");
  await page.getByRole("banner").getByRole("link", { name: "Log in" }).click();
  await expect(page).toHaveTitle("Log in - mikao");

  await logIn(page, name, "a wrong password");
  await expect(page.getByRole("alert")).toHaveText("Wrong name or password.");
  expect(path(page)).toBe("/login");
  await logIn(page, name, password);
  await expect(page).toHaveTitle("Your accounts - mikao");
  expect(path(page)).toBe("/");
  await expect(page.getByRole("banner")).toContainText(name);

  const session = (await context.cookies()).find(
    (cookie) => cookie.name === "__Host-mikao-session",
  );
  expect(session).toMatchObject({
    httpOnly: true,
    secure: true,
    sameSite: "Lax",
  });

  await openMenu(page);
  await page.getByRole("button", { name: "Log out" }).click();
  await expect(page.locator("h1")).toContainText("side by side");
  await expect(page.getByRole("banner")).not.toContainText(name);
  await page.goto("/settings/account");
  expect(path(page)).toBe("/login?next=%2Fsettings%2Faccount");
  // Not even the old cookie works any more.
  await context.addCookies([session as NonNullable<typeof session>]);
  await page.goto("/settings/account");
  await expect(page).toHaveTitle("Log in - mikao");
  expect(serious(problems)).toEqual([]);
});

test("after the login the page asked for is shown", async ({ page }) => {
  const name = addUser(password);
  await page.goto("/settings/account?from=test");
  await logIn(page, name, password);
  await expect(page.locator("h1")).toHaveText(`Settings of ${name}`);
  expect(path(page)).toBe("/settings/account?from=test");
  // It leads there at once now, and never to another site.
  await page.goto("/login?next=/settings/account");
  expect(path(page)).toBe("/settings/account");
  await page.goto("/login?next=//example.com/");
  expect(path(page)).toBe("/");
});

test("changing the password ends the other sessions", async ({
  page,
  browser,
  baseURL,
  problems,
}) => {
  const name = addUser(password);
  const context = await browser.newContext({ baseURL: baseURL ?? "" });
  const second = await context.newPage();
  for (const each of [page, second]) {
    await each.goto("/login?next=/settings/account");
    await logIn(each, name, password);
    await expect(each.locator("h1")).toHaveText(`Settings of ${name}`);
  }
  await page.reload();
  const sessions = page.locator(".sessions li");
  await expect(sessions).toHaveCount(2);

  async function change(current: string, next: string) {
    await page.getByLabel("Current password").fill(current);
    await page.getByLabel(/^New password(At|$)/).fill(next);
    await page.getByLabel("New password again").fill(next);
    await page.getByRole("button", { name: "Change password" }).click();
  }
  await change(password, "short");
  await expect(page.getByRole("alert")).toContainText("15 characters");
  await change("a wrong password", other);
  await expect(page.getByRole("alert")).toContainText("is wrong");
  await change(password, other);
  await expect(page.getByRole("status").first()).toContainText("is changed");
  await expect(page.getByLabel("Current password")).toHaveValue("");
  await expect(sessions).toHaveCount(1);
  // The browser has the new session.
  await page.reload();
  await expect(page.locator("h1")).toHaveText(`Settings of ${name}`);

  // Following a link without a session leads to the login and back.
  await second.getByRole("link", { name: "mikao" }).click();
  await expect(second.locator("h1")).toContainText("side by side");
  await expect(second.getByRole("banner")).not.toContainText(name);
  await second.goBack();
  await expect(second).toHaveTitle("Log in - mikao");
  await logIn(second, name, other);
  await expect(second.locator("h1")).toHaveText(`Settings of ${name}`);
  await context.close();
  expect(serious(problems)).toEqual([]);
});

test("a session ended elsewhere", async ({ page, browser, baseURL }) => {
  const name = addUser(password);
  const context = await browser.newContext({ baseURL: baseURL ?? "" });
  const second = await context.newPage();
  for (const each of [second, page]) {
    await each.goto("/login?next=/settings/account");
    await logIn(each, name, password);
    await expect(each.locator("h1")).toHaveText(`Settings of ${name}`);
  }
  await page.getByRole("button", { name: /^End the session/ }).click();
  await expect(page.locator(".sessions li")).toHaveCount(1);

  // What the reader does next leads to the login, and back again.
  await second.getByLabel("Current password").fill(password);
  await second.getByLabel(/^New password(At|$)/).fill(other);
  await second.getByLabel("New password again").fill(other);
  await second.getByRole("button", { name: "Change password" }).click();
  await expect(second).toHaveTitle("Log in - mikao");
  expect(path(second)).toBe("/login?next=%2Fsettings%2Faccount");
  await logIn(second, name, password);
  await expect(second.locator("h1")).toHaveText(`Settings of ${name}`);
  await context.close();
});
