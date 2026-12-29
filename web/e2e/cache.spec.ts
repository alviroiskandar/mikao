import { expect, type Page } from "@playwright/test";

import { arrange, column } from "./arrange";
import { addUser, connect, type Misskey } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";

/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

interface Account {
  username: string;
  server: Misskey;
  /** The path of its pages. */
  base: string;
}

let accounts = 0;

async function logIn(page: Page, user: string) {
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL("/");
}

/** Adds an account of the server to a user of mikao. */
async function addAccount(
  user: string,
  server: Misskey,
  username: string,
): Promise<Account> {
  const key = await server.addKey(
    username,
    "read:account",
    "read:notifications",
    "write:notifications",
    "write:reactions",
  );
  connect(user, server.url, key);
  return { username, server, base: `/a/${username}@${server.host}` };
}

/** Logs in a new user with an account. */
async function start(page: Page, server: Misskey, streams = false) {
  await server.forgetNotes();
  await server.setStreaming(streams);
  const user = addUser(password);
  const account = await addAccount(user, server, `cache${++accounts}`);
  await logIn(page, user);
  return account;
}

const addNotes = ({ server, username }: Account, ...texts: string[]) =>
  server.addNotes(
    ...texts.map((text) => ({ by: "uma", onlyFor: username, text })),
  );
const numbered = (name: string, length: number) =>
  Array.from({ length }, (_, i) => `${name} ${i + 1}.`);

const texts = (page: Page) => page.locator(".notes > li .mfm");
const note = (page: Page, text: string) =>
  page.locator("[data-anchor]").filter({ hasText: text }).first();
const top = (page: Page, text: string) =>
  note(page, text).evaluate((element) =>
    Math.round(element.getBoundingClientRect().top),
  );
const tab = (page: Page, name: string) =>
  page
    .getByRole("navigation", { name: "Timelines" })
    .getByRole("link", { name, exact: true });
const heading = (page: Page) => page.locator("h1");

/** Has a server of mikao's answers wait until it is told to go on. */
async function holdPages(page: Page) {
  let release = () => {};
  const released = new Promise<void>((done) => {
    release = done;
  });
  await page.route("**/api/v1/pages/**", async (route) => {
    await released;
    await route.continue().catch(() => {});
  });
  return async () => {
    release();
    await page.unroute("**/api/v1/pages/**");
  };
}

test.afterEach(async ({ misskeys }) => {
  // Other tests see how it is without.
  for (const server of misskeys) await server.setStreaming(false);
});

for (const streams of [true, false]) {
  test(`Home, Local and Home again, ${streams ? "with" : "without"} a stream`, async ({
    page,
    misskeys: [server],
    problems,
  }) => {
    const account = await start(page, server, streams);
    await addNotes(account, "first", "second");
    await page.goto(`${account.base}/home`);
    await expect(texts(page)).toHaveText(["second", "first"]);
    await tab(page, "Local").click();
    await expect(heading(page)).toHaveText("Local");
    await addNotes(account, "third");

    // It shows before mikao has told anything new.
    const release = await holdPages(page);
    await tab(page, "Home").click();
    await expect(heading(page)).toHaveText("Home");
    await expect(texts(page)).toHaveText(["second", "first"]);
    await release();
    await expect(texts(page)).toHaveText(["third", "second", "first"]);
    if (streams) {
      await expect(page.getByRole("main")).toContainText(
        "appear by themselves",
      );
      await addNotes(account, "fourth");
      await expect(texts(page).first()).toHaveText("fourth");
    }
    expect(serious(problems)).toEqual([]);
  });
}

test("pages show at once that one has not been to", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const account = await start(page, server);
  await addNotes(account, "first");
  const loaded = ["local", "global"].map((name) =>
    page.waitForResponse((response) =>
      response.url().endsWith(`/api/v1/pages${account.base}/${name}`),
    ),
  );
  await page.goto(`${account.base}/home`);
  await expect(texts(page)).toHaveText(["first"]);
  for (const response of await Promise.all(loaded)) await response.finished();

  const release = await holdPages(page);
  await tab(page, "Local").click();
  // Nothing answers now, so this is from memory. The note is in Home alone.
  await expect(heading(page)).toHaveText("Local");
  await expect(texts(page)).toHaveCount(0);
  await tab(page, "Global").click();
  await expect(heading(page)).toHaveText("Global");
  await tab(page, "Home").click();
  await expect(texts(page)).toHaveText(["first"]);
  await release();
  expect(serious(problems)).toEqual([]);
});

test("without a stream, a page looks for new notes by itself", async ({
  page,
  misskeys: [server],
}) => {
  await page.clock.install();
  const account = await start(page, server);
  await addNotes(account, "old");
  await page.goto(`${account.base}/home`);
  await expect(texts(page)).toHaveText(["old"]);
  await addNotes(account, "new");
  await page.clock.runFor(61_000);
  await expect(texts(page)).toHaveText(["new", "old"]);
  await expect(page.getByText("Show newer notes")).toHaveCount(0);
});

test("far down in a timeline, and there again by a link", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const account = await start(page, server);
  await addNotes(account, ...numbered("old", 60));
  await page.goto(`${account.base}/home`);
  await page.getByRole("link", { name: "Show older notes" }).click();
  await expect(texts(page)).toHaveCount(60);
  await note(page, "old 12.").scrollIntoViewIfNeeded();
  await page.evaluate(() => scrollBy(0, 60));
  const before = await top(page, "old 12.");
  // The tabs are far up.
  await tab(page, "Local").evaluate((link: HTMLElement) => link.click());
  await expect(heading(page)).toHaveText("Local");
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);
  await addNotes(account, ...numbered("new", 5));
  await server.calls();

  await tab(page, "Home").click();
  await expect(heading(page)).toHaveText("Home");
  expect(Math.abs((await top(page, "old 12.")) - before)).toBeLessThan(3);
  const above = page.getByRole("button", { name: "5 new notes above" });
  await expect(above).toBeVisible();
  await expect(texts(page)).toHaveCount(65);
  expect(Math.abs((await top(page, "old 12.")) - before)).toBeLessThan(3);
  // The notes on the screen are asked for again, too.
  await expect
    .poll(async () => (await server.calls()).length)
    .toBeGreaterThan(0);
  expect(Math.abs((await top(page, "old 12.")) - before)).toBeLessThan(3);
  await above.click();
  await expect(note(page, "new 5.")).toBeInViewport();
  expect(serious(problems)).toEqual([]);
});

for (const where of ["a page", "a column"]) {
  test(`what is new above stays so until one has seen it, in ${where}`, async ({
    page,
    misskeys: [server],
  }) => {
    const account = await start(page, server);
    await addNotes(account, ...numbered("old", 30));
    const isColumn = where === "a column";
    if (isColumn) await arrange(page, "a:0:home");
    await page.goto(isColumn ? "/columns" : `${account.base}/home`);
    const part = isColumn ? column(page, "a") : page.getByRole("main");
    const scroller = isColumn ? part.locator(".column-scroller") : null;
    const thread = async () => {
      await part
        .locator("[data-anchor]")
        .filter({ hasText: "old 12." })
        .locator("a:has(time)")
        .click();
      await expect(part.locator(".thread-note")).toBeVisible();
    };
    const above = (count: number) =>
      page.getByRole("button", { name: `${count} new notes above` });
    const any = page.getByRole("button", { name: /new notes? above/ });

    await thread();
    await addNotes(account, ...numbered("new", 3));
    await page.goBack();
    await expect(above(3)).toBeVisible();
    await thread();
    await page.goBack();
    await expect(above(3)).toBeVisible();
    // What comes while one is away counts, too.
    await thread();
    await addNotes(account, ...numbered("newer", 2));
    await page.goBack();
    await expect(above(5)).toBeVisible();

    // Whoever has been led there has seen them.
    await above(5).click();
    await expect(part.getByText("newer 2.")).toBeInViewport();
    await expect(any).toHaveCount(0);
    await thread();
    await page.goBack();
    await expect(part.getByText("old 12.")).toBeInViewport();
    await page.waitForTimeout(500);
    await expect(any).toHaveCount(0);

    // Loading the page anew brings another list, of which nothing is new.
    await thread();
    await addNotes(account, ...numbered("last", 3));
    await page.goBack();
    await expect(above(3)).toBeVisible();
    await part
      .getByRole("link", { name: "Look for notes" })
      .evaluate((link: HTMLElement) => link.click());
    await expect(any).toHaveCount(0);
    await expect(part.getByText("last 3.")).toBeAttached();
    const scrolled = () =>
      scroller
        ? scroller.evaluate((element) => element.scrollTop)
        : page.evaluate(() => scrollY);
    expect(await scrolled()).toBeGreaterThan(300);
  });
}

test("a server that is down does not take the pages away", async ({
  page,
  misskeys: [server],
}) => {
  const account = await start(page, server);
  await addNotes(account, "a note");
  const refresh = page.getByRole("link", { name: "Look for notes" });
  await page.goto(`${account.base}/home`);
  await tab(page, "Local").click();
  await expect(heading(page)).toHaveText("Local");
  await server.setDown(true);
  try {
    const answered = page.waitForResponse((r) => r.url().endsWith("/home"));
    await tab(page, "Home").click();
    await expect(heading(page)).toHaveText("Home");
    expect((await answered).status()).toBe(503);
    await expect(texts(page)).toHaveText(["a note"]);
    const alert = page.getByRole("main").getByRole("alert");
    await expect(alert).toContainText("This page may be old.");
    // Nor does asking for it.
    await refresh.click();
    await expect(refresh).toHaveAttribute("aria-busy", "false");
    await expect(alert).toContainText("This page may be old.");
    await expect(texts(page)).toHaveText(["a note"]);
  } finally {
    await server.setDown(false);
  }
  await addNotes(account, "another one");
  await refresh.click();
  await expect(texts(page)).toHaveText(["another one", "a note"]);
  await expect(page.getByRole("main").getByRole("alert")).toHaveCount(0);
});

test("a logout in another tab takes everything away", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const account = await start(page, server);
  await addNotes(account, "private");
  await page.goto(`${account.base}/home`);
  await expect(texts(page)).toHaveText(["private"]);
  await tab(page, "Local").click();
  await expect(heading(page)).toHaveText("Local");

  const other = await context.newPage();
  await other.goto("/");
  await openMenu(other);
  await other.getByRole("button", { name: "Log out" }).click();
  await expect(
    other.getByRole("banner").getByRole("link", { name: "Log in" }),
  ).toBeVisible();

  const release = await holdPages(page);
  await tab(page, "Home").click();
  await page.waitForTimeout(500);
  await expect(heading(page)).toHaveText("Local");
  await expect(page.getByText("private")).toHaveCount(0);
  await release();
  await expect(page).toHaveTitle("Log in - mikao");
});

test("a session that ends elsewhere takes the page away", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const account = await start(page, server);
  await addNotes(account, "private");
  await page.goto(`${account.base}/home`);
  await expect(texts(page)).toHaveText(["private"]);
  await tab(page, "Local").click();
  await expect(heading(page)).toHaveText("Local");
  // As from another device: this browser hears nothing of it.
  await context.clearCookies();
  await tab(page, "Home").click();
  await expect(page).toHaveTitle("Log in - mikao");
  await expect(page.getByText("private")).toHaveCount(0);
});

test("another user of the same browser sees nothing of the first", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const account = await start(page, server);
  await addNotes(account, "for the first");
  await page.goto(`${account.base}/home`);
  await expect(texts(page)).toHaveText(["for the first"]);
  await tab(page, "Local").click();
  await expect(heading(page)).toHaveText("Local");

  // The second one has connected the same account.
  const second = addUser(password);
  await addAccount(second, server, account.username);
  const other = await context.newPage();
  await other.goto("/");
  await openMenu(other);
  await other.getByRole("button", { name: "Log out" }).click();
  await expect(
    other.getByRole("banner").getByRole("link", { name: "Log in" }),
  ).toBeVisible();
  await logIn(other, second);

  await server.forgetNotes();
  await addNotes(account, "for the second");
  const release = await holdPages(page);
  await tab(page, "Home").click();
  await page.waitForTimeout(500);
  await expect(page.getByText("for the first")).toHaveCount(0);
  await release();
  await expect(texts(page)).toHaveText(["for the second"]);
});
