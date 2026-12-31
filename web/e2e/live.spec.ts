import { type BrowserContext, expect, type Page } from "@playwright/test";

import { addUser, connect, type Misskey, mikao } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";

/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

interface Account {
  username: string;
  server: Misskey;
  /** What the command line calls it. */
  address: string;
  /** The path of its pages. */
  base: string;
}

let accounts = 0;

/** Logs in a new user with an account on each of the servers. */
async function start(page: Page, ...servers: Misskey[]): Promise<Account[]> {
  const user = addUser(password);
  const username = `live${++accounts}`;
  const permissions = [
    "read:account",
    "read:notifications",
    "write:notifications",
    "write:reactions",
  ];
  const made = servers.map(async (server) => {
    connect(user, server.url, await server.addKey(username, ...permissions));
    await server.forgetNotes();
    await server.setStreaming(true);
    const address = `${username}@${server.host}`;
    return { username, server, address, base: `/a/${address}` };
  });
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL("/");
  return Promise.all(made);
}

const addNotes = ({ server, username }: Account, ...texts: string[]) =>
  server.addNotes(
    ...texts.map((text) => ({ by: "uma", onlyFor: username, text })),
  );
const numbered = (name: string, length: number) =>
  Array.from({ length }, (_, i) => `${name} ${i + 1}.`);

const note = (page: Page, text: string) =>
  page.locator("[data-anchor]").filter({ hasText: text }).first();
const texts = (page: Page) => page.locator(".notes > li .mfm");
const isLive = (page: Page) =>
  expect(page.getByRole("main")).toContainText("appear by themselves");
const top = (page: Page, text: string) =>
  note(page, text).evaluate((element) =>
    Math.round(element.getBoundingClientRect().top),
  );

async function openTab(context: BrowserContext, path: string) {
  const page = await context.newPage();
  await page.goto(path);
  await isLive(page);
  return page;
}

test.afterEach(async ({ misskeys }) => {
  // Other tests see how it is without.
  for (const server of misskeys) await server.setStreaming(false);
});

test("two accounts in two tabs, and two tabs with one stream", async ({
  page,
  context,
  misskeys,
  problems,
}) => {
  const [alice, bob] = (await start(page, ...misskeys)) as [Account, Account];
  await addNotes(alice, "first for alice");
  await addNotes(bob, "first for bob");
  const before = await alice.server.streams(alice.username);
  await page.goto(`${alice.base}/home`);
  await isLive(page);
  const second = await openTab(context, `${alice.base}/home`);
  const other = await openTab(context, `${bob.base}/home`);
  expect(
    (await alice.server.streams(alice.username)).opened - before.opened,
  ).toBe(1);

  await addNotes(alice, "news for alice");
  await addNotes(bob, "news for bob");
  for (const tab of [page, second]) {
    await expect(texts(tab)).toHaveText(["news for alice", "first for alice"]);
  }
  await expect(texts(other)).toHaveText(["news for bob", "first for bob"]);

  await alice.server.notify({ for: alice.username, type: "test" });
  const sections = (tab: Page) =>
    tab.getByRole("navigation", { name: "This account" });
  for (const tab of [page, second]) {
    await expect(sections(tab)).toContainText("Notifications 1 unread");
  }
  await expect(sections(other)).not.toContainText("unread");

  // The next page of the same account goes on with it.
  await page.getByRole("link", { name: "Local", exact: true }).click();
  await isLive(page);
  await expect(page.locator("h1")).toHaveText("Local");
  expect(
    (await alice.server.streams(alice.username)).opened - before.opened,
  ).toBe(1);
  expect(serious(problems)).toEqual([]);
});

test("new notes do not move what one reads", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, ...numbered("old", 30));
  await page.goto(`${account.base}/home`);
  await isLive(page);
  await page.evaluate(() => scrollBy(0, 700));
  const reading = await note(page, "old 2").evaluate(
    () =>
      [...document.querySelectorAll("[data-anchor]")].find(
        (element) => element.getBoundingClientRect().bottom > 0,
      )?.textContent ?? "",
  );
  const text = /old \d+\./.exec(reading)?.[0] ?? "";
  const before = await top(page, text);
  await addNotes(account, ...numbered("new", 7));
  const button = page.getByRole("button", { name: "7 new notes above" });
  await expect(button).toBeVisible();
  expect(Math.abs((await top(page, text)) - before)).toBeLessThan(3);
  await button.click();
  await expect(note(page, "new 7.")).toBeInViewport();
  await expect(button).toHaveCount(0);
  expect(serious(problems)).toEqual([]);
});

test("a click that leads up counts, also while the list changes", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, ...numbered("old", 30));
  await page.goto(`${account.base}/home`);
  await isLive(page);
  await page.evaluate(() => scrollBy(0, 700));
  await addNotes(account, ...numbered("new", 7));
  const button = page.getByRole("button", { name: "7 new notes above" });
  await expect(button).toBeVisible();
  // The click comes after the place was remembered for the next change, and
  // before that change shows.
  await button.evaluate((element: HTMLElement) => {
    const measure = Element.prototype.getBoundingClientRect;
    Element.prototype.getBoundingClientRect = function () {
      if (this instanceof HTMLElement && this.dataset.anchor !== undefined) {
        Element.prototype.getBoundingClientRect = measure;
        queueMicrotask(() => {
          element.click();
          document.body.dataset.clicked = String(scrollY);
        });
      }
      return measure.call(this);
    };
  });
  await addNotes(account, "the last");
  await expect(note(page, "the last")).toBeAttached();
  await expect(page.locator("body")).toHaveAttribute("data-clicked", "0");
  await expect(note(page, "the last")).toBeInViewport();
  await expect(
    page.getByRole("button", { name: /new notes? above/ }),
  ).toHaveCount(0);
});

test("a gap is caught up", async ({ page, misskeys: [server] }) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "old");
  await page.goto(`${account.base}/home`);
  await isLive(page);
  await server.setStreaming(false);
  await server.endStreams();
  await expect(page.getByRole("main")).not.toContainText(
    "appear by themselves",
  );
  await addNotes(account, "missed 1", "missed 2");
  await server.setStreaming(true);
  await isLive(page);
  await addNotes(account, "next");
  await expect(texts(page)).toHaveText(["next", "missed 2", "missed 1", "old"]);
});

test("changes of a note show in every tab", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "a note");
  await page.goto(`${account.base}/home`);
  await isLive(page);
  const second = await openTab(context, `${account.base}/home`);
  await note(page, "a note").getByRole("button", { name: "React" }).click();
  await page.getByLabel("Search").fill("tada");
  await page.getByRole("button", { name: /tada/ }).first().click();
  for (const tab of [page, second]) {
    await expect(
      note(tab, "a note").getByRole("button", { name: "🎉 1", pressed: true }),
    ).toBeVisible();
  }
});

test("new notifications are marked once they were seen", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/notifications`);
  await isLive(page);
  await server.notify({ for: account.username, type: "follow", by: "uma" });
  await expect(page.locator(".notes > li")).toHaveCount(1);
  await expect.poll(() => server.unread(account.username)).toBe(0);
});

test("a stream ends with the connection and with the session", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "old");
  await page.goto(`${account.base}/home`);
  await isLive(page);
  mikao("account", "disable", account.address);
  await expect
    .poll(async () => (await server.streams(account.username)).open)
    .toBe(0);
  await expect(page.getByRole("main")).not.toContainText(
    "appear by themselves",
  );
  mikao("account", "enable", account.address);
  await page.reload();
  await isLive(page);
  const other = await context.newPage();
  await other.goto("/");
  await openMenu(other);
  await other.getByRole("button", { name: "Log out" }).click();
  await expect(
    other.getByRole("banner").getByRole("link", { name: "Log in" }),
  ).toBeVisible();
  // mikao keeps it a little longer than its readers.
  await expect
    .poll(async () => (await server.streams(account.username)).open, {
      timeout: 30_000,
    })
    .toBe(0);
  await addNotes(account, "not for a stranger");
  await page.waitForTimeout(500);
  await expect(texts(page)).toHaveText(["old"]);
});

test("at the top, new notes show at once", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, ...numbered("old", 30));
  await page.goto(`${account.base}/home`);
  await isLive(page);
  const above = page.getByRole("button", { name: /new notes? above/ });
  const scrolled = () => page.evaluate(() => scrollY);
  for (const text of ["one", "two", "three"]) {
    await addNotes(account, text);
    await expect(texts(page).first()).toHaveText(text);
    await expect(note(page, text)).toBeInViewport();
    expect(await scrolled()).toBe(0);
    await expect(above).toHaveCount(0);
  }

  // What opens for a note stays beside it.
  const before = await top(page, "three");
  await note(page, "three").getByRole("button", { name: "React" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await addNotes(account, ...numbered("four", 7));
  await expect(note(page, "four 7.")).toBeAttached();
  expect(Math.abs((await top(page, "three")) - before)).toBeLessThan(3);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(above).toHaveText("7 new notes above");
  await above.click();
  await addNotes(account, "five");
  await expect(note(page, "five")).toBeInViewport();
  expect(await scrolled()).toBe(0);
  await expect(above).toHaveCount(0);
  expect(serious(problems)).toEqual([]);
});

test("at the top, the newest show after a large gap", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "old");
  await page.goto(`${account.base}/home`);
  await isLive(page);
  await server.setStreaming(false);
  await server.endStreams();
  await expect(page.getByRole("main")).not.toContainText(
    "appear by themselves",
  );
  await addNotes(account, ...numbered("missed", 150));
  await server.setStreaming(true);
  await expect(note(page, "missed 150.")).toBeInViewport();
  await isLive(page);
  expect(await page.evaluate(() => scrollY)).toBe(0);
  await addNotes(account, "next");
  await expect(note(page, "next")).toBeInViewport();
});
