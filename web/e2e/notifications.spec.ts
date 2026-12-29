import { expect, type Page } from "@playwright/test";

import { addUser, connect, type Misskey } from "./servers";
import { test } from "./test";

const password = "correct horse battery staple";

interface Account {
  username: string;
  server: Misskey;
  /** The path of its pages. */
  base: string;
}

let accounts = 0;

/**
 * Logs in a new user with an account on each of the servers. What
 * notifications they have at first must be made in prepare: mikao may keep
 * their number for a minute, and is asked for it after the login.
 */
async function start(
  page: Page,
  servers: Misskey[],
  prepare: (first: Account, second: Account) => Promise<unknown>,
) {
  const user = addUser(password);
  const username = `n${++accounts}`;
  const made: Account[] = [];
  for (const server of servers) {
    const key = await server.addKey(
      username,
      "read:account",
      "read:notifications",
      "write:notifications",
    );
    connect(user, server.url, key);
    made.push({ username, server, base: `/a/${username}@${server.host}` });
  }
  await prepare(...(made as [Account, Account]));
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL("/");
  return made as [Account, Account];
}

const follow = ({ server, username }: Account, by: string) =>
  server.notify({ for: username, type: "follow", by });
const unread = ({ server, username }: Account) => server.unread(username);

const items = (page: Page) => page.locator(".notification");
/** The mark in the navigation of the account that is shown. */
const mine = (page: Page) => page.locator("nav.navigation .unread");
/** The mark on the closed switcher, for all other accounts. */
const others = (page: Page) => page.locator(".who .unread");

/** Longer than it takes to count as seen. */
const aMoment = 2_500;

/** Chromium takes every tab of a test for one that shows. */
const setHidden = (page: Page, hidden: boolean) =>
  page.evaluate((hidden) => {
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      get: () => (hidden ? "hidden" : "visible"),
    });
    document.dispatchEvent(new Event("visibilitychange"));
  }, hidden);

test("the unread marks of two accounts", async ({
  page,
  misskeys,
  problems,
}) => {
  const [alice, bob] = await start(page, misskeys, async (alice, bob) => {
    await follow(alice, "uma");
    await follow(alice, "vic");
    await follow(bob, "wim");
  });

  await page.goto(`${alice.base}/home`);
  await expect(mine(page)).toHaveText("2 unread");
  await expect(others(page)).toHaveText("1 unread");
  await page.locator(".who").click();
  await expect(
    page.getByRole("link", { name: /^1 unread notifications of/ }),
  ).toHaveAttribute("href", `${bob.base}/notifications`);
  await page.keyboard.press("Escape");

  // What one account has seen is read there and nowhere else.
  await page.getByRole("link", { name: /^Notifications/ }).click();
  await expect(items(page)).toHaveCount(2);
  await expect(items(page).first()).toContainText("The vic followed you");
  await expect(mine(page)).toHaveCount(0);
  await expect(others(page)).toHaveText("1 unread");
  expect(await unread(alice)).toBe(0);
  expect(await unread(bob)).toBe(1);

  await page.locator(".who").click();
  await page.getByRole("link", { name: /^1 unread notifications of/ }).click();
  await expect(page).toHaveTitle(/^n\d+@.*: Notifications - mikao$/);
  await expect(items(page)).toHaveCount(1);
  await expect(others(page)).toHaveCount(0);
  await expect.poll(() => unread(bob)).toBe(0);
  expect(problems).toEqual([]);
});

test("a tab in the background marks nothing", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = await start(page, [server], async (account) =>
    follow(account, "uma"),
  );
  await page.addInitScript(() => {
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      get: () => "hidden",
    });
  });
  await page.goto(`${account.base}/notifications`);
  await expect(items(page)).toHaveCount(1);
  await page.waitForTimeout(aMoment);
  expect(await unread(account)).toBe(1);

  // One arrives before the reader comes. It has to be seen as well.
  await follow(account, "vic");
  await setHidden(page, false);
  await expect(items(page)).toHaveCount(2);
  await page.evaluate(() => scrollTo(0, 0));
  await expect.poll(() => unread(account)).toBe(0);
  expect(problems).toEqual([]);
});

test("new ones count as seen only once they are on the screen", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = await start(page, [server], async (account) => {
    for (let i = 0; i < 25; i++) await follow(account, `f${i}`);
  });
  await page.goto(`${account.base}/notifications`);
  await expect(items(page)).toHaveCount(25);
  await expect.poll(() => unread(account)).toBe(0);
  await page.evaluate(() => scrollTo(0, 900));
  const link = (name: RegExp) =>
    page.getByRole("navigation", { name: "This account" }).getByRole("link", {
      name,
    });
  await link(/^Timelines/).click();
  await expect(page.locator("h1")).toHaveText("Home");
  await follow(account, "vic");

  // The old list shows where one left it, with the new one above.
  await link(/^Notifications/).click();
  const above = page.getByRole("button", { name: "1 new notification above" });
  await expect(above).toBeVisible();
  await expect(items(page)).toHaveCount(26);
  expect(await page.evaluate(() => scrollY)).toBeGreaterThan(700);
  await page.waitForTimeout(aMoment);
  expect(await unread(account)).toBe(1);
  await expect(mine(page)).toHaveText("1 unread");
  await above.click();
  await expect(items(page).first()).toBeInViewport();
  await expect.poll(() => unread(account)).toBe(0);
  await expect(mine(page)).toHaveCount(0);

  // Whoever left at the top sees what is new at once.
  await link(/^Timelines/).click();
  await expect(page.locator("h1")).toHaveText("Home");
  await follow(account, "wim");
  await page.goBack();
  await expect(items(page).first()).toContainText("The wim followed you");
  await expect(items(page).first()).toBeInViewport();
  await expect.poll(() => unread(account)).toBe(0);
  expect(problems).toEqual([]);
});

test("a server that is down delays no page", async ({
  page,
  misskeys: [server, broken],
}) => {
  const [alice, bob] = await start(page, [server, broken], async (alice) =>
    follow(alice, "uma"),
  );
  await broken.setDown(true);
  try {
    await page.goto(`${alice.base}/home`);
    await expect(mine(page)).toHaveText("1 unread");
    await expect(others(page)).toHaveCount(0);
    await page.goto(`${bob.base}/notifications`);
    await expect(page.locator("h1")).toHaveText("A problem with the server");
  } finally {
    await broken.setDown(false);
  }
});

test("notifications without the script", async ({
  page,
  context,
  browser,
  baseURL,
  rendered,
  misskeys: [server],
}) => {
  test.skip(!rendered, "Without the renderer, the script has to show pages.");
  const [account] = await start(page, [server], async () => {});
  for (let i = 1; i <= 32; i++) await follow(account, `f${i}`);
  const plain = await browser.newContext({
    baseURL: baseURL ?? "",
    javaScriptEnabled: false,
    storageState: await context.storageState(),
  });
  const tab = await plain.newPage();
  await tab.goto(`${account.base}/notifications`);
  await expect(items(tab)).toHaveCount(30);
  await tab.getByRole("link", { name: "Show older ones" }).click();
  await expect(items(tab)).toHaveCount(2);
  await tab.waitForTimeout(aMoment);
  expect(await unread(account)).toBe(32);
  await plain.close();
});
