import { expect, type Page } from "@playwright/test";

import { addUser, connect, type Misskey } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";

/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

/** An account whose home timeline has notes of its own. */
interface Account {
  username: string;
  server: Misskey;
  /** The path of its pages. */
  base: string;
}

let accounts = 0;

/** Logs in a new user with an account on each of the servers. */
async function start(page: Page, ...servers: Misskey[]): Promise<Account[]> {
  const user = addUser(password);
  const username = `u${++accounts}`;
  const made = servers.map(async (server) => {
    await server.forgetNotes();
    connect(user, server.url, await server.addKey(username, "read:account"));
    return { username, server, base: `/a/${username}@${server.host}` };
  });
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL("/");
  return Promise.all(made);
}

/** Makes notes with the texts "<name> 1." and so on. */
const addNotes = (
  { server, username }: Account,
  name: string,
  length: number,
  more: { replyId?: string } = {},
) =>
  server.addNotes(
    ...Array.from({ length }, (_, i) => ({
      by: "uma",
      onlyFor: username,
      text: `${name} ${i + 1}.${"\nwith more lines".repeat(i % 4)}`,
      ...more,
    })),
  );

const notes = (page: Page) => page.locator(".notes > li");
const note = (page: Page, text: string) =>
  page.locator("[data-anchor]").filter({ hasText: text }).first();
const link = (page: Page, name: string) =>
  page.getByRole("main").getByRole("link", { name, exact: true });
const top = (page: Page, text: string) =>
  note(page, text).evaluate((element) =>
    Math.round(element.getBoundingClientRect().top),
  );
/** Clicks without scrolling to the element first. */
const press = (page: Page, name: string) =>
  link(page, name).evaluate((element: HTMLElement) => element.click());

test("two accounts in two tabs", async ({
  page,
  context,
  misskeys,
  problems,
}) => {
  const [alice, bob] = (await start(page, ...misskeys)) as [Account, Account];
  await addNotes(alice, "for alice", 40);
  await addNotes(bob, "for bob", 40);
  const other = await context.newPage();
  await page.goto(`${alice.base}/home`);
  await other.goto(`${bob.base}/home`);
  for (const [tab, mine, theirs] of [
    [page, "for alice", "for bob"],
    [other, "for bob", "for alice"],
  ] as const) {
    await expect(notes(tab)).toHaveCount(30);
    await link(tab, "Show older notes").click();
    await expect(notes(tab)).toHaveCount(40);
    await expect(notes(tab).filter({ hasText: mine })).toHaveCount(40);
    await expect(notes(tab).filter({ hasText: theirs })).toHaveCount(0);
  }
  await note(page, "for alice 40.").locator("a:has(time)").click();
  await expect(page.locator("h1")).toHaveText("Note");
  await expect(notes(other)).toHaveCount(40);
  // The pictures of a server for development show.
  const avatar = page.locator(".thread-note img.avatar");
  await expect
    .poll(() =>
      avatar.evaluate((image: HTMLImageElement) => image.naturalWidth),
    )
    .toBeGreaterThan(0);
  await avatar.click();
  await expect(page).toHaveURL(/\/users\//);
  await expect(page.locator(".profile")).toBeVisible();
  expect(serious(problems)).toEqual([]);
});

test("newer notes do not move what one reads", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "old", 40);
  // Where the list does not begin with the newest, one has to ask for them.
  await page.goto(`${account.base}/home?until=z`);
  await expect(notes(page)).toHaveCount(30);

  await addNotes(account, "new", 9);
  const before = await top(page, "old 40.");
  await link(page, "Show newer notes").click();
  await expect(page.getByRole("status")).toHaveText("9 newer notes above.");
  await expect(notes(page)).toHaveCount(39);
  expect(Math.abs((await top(page, "old 40.")) - before)).toBeLessThan(3);
  expect(await page.evaluate(() => scrollY)).toBeGreaterThan(300);

  // The same from further down.
  await page.evaluate(() => scrollBy(0, 700));
  await addNotes(account, "newest", 5);
  const reading = await top(page, "old 38.");
  await press(page, "Show newer notes");
  await expect(notes(page)).toHaveCount(44);
  expect(Math.abs((await top(page, "old 38.")) - reading)).toBeLessThan(3);
  await press(page, "Show newer notes");
  await expect(page.getByRole("status")).toHaveText("There is nothing newer.");
  expect(Math.abs((await top(page, "old 38.")) - reading)).toBeLessThan(3);

  // Older ones go on without a gap, to the end.
  await link(page, "Show older notes").click();
  await expect(notes(page)).toHaveCount(54);
  await link(page, "Show older notes").click();
  await expect(page.getByRole("main")).toContainText(
    "There are no older notes",
  );
  const order = await notes(page).evaluateAll((items) =>
    items.map((item) => item.getAttribute("data-anchor")),
  );
  expect(order).toEqual([...new Set(order)].sort().reverse());
  expect(serious(problems)).toEqual([]);
});

test("a very long timeline stays small, and loads again what it lost", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "note", 250);
  await page.goto(`${account.base}/home`);
  for (let shown = 60; shown <= 210; shown += 30) {
    await link(page, "Show older notes").click();
    await expect(notes(page)).toHaveCount(Math.min(shown, 200));
  }
  await expect(note(page, "note 250.")).toHaveCount(0);
  await note(page, "note 41.").scrollIntoViewIfNeeded();
  const reading = await top(page, "note 41.");
  await press(page, "Show older notes");
  await expect(note(page, "note 15.")).toBeAttached();
  await expect(notes(page)).toHaveCount(200);
  expect(Math.abs((await top(page, "note 41.")) - reading)).toBeLessThan(3);
  await press(page, "Show newer notes");
  await expect(note(page, "note 240.")).toBeAttached();
  await expect(notes(page)).toHaveCount(200);
});

test("going back finds the timeline as it was", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "note", 69);
  const { username } = account;
  const text = "content\n".repeat(15);
  await server.addNotes({ by: "uma", onlyFor: username, cw: "careful", text });
  await page.goto(`${account.base}/home`);
  await link(page, "Show older notes").click();
  await expect(notes(page)).toHaveCount(60);
  // It is closed again afterwards, so all that follows is higher up.
  await page.getByRole("button", { name: "Show content" }).click();
  await note(page, "note 22.").scrollIntoViewIfNeeded();
  await page.evaluate(() => scrollBy(0, 100));
  const before = await top(page, "note 22.");
  await note(page, "note 22.").locator("a:has(time)").click();
  await expect(page.locator("h1")).toHaveText("Note");
  expect(await page.evaluate(() => scrollY)).toBe(0);

  // Neither a server that is down nor new notes move it.
  await addNotes(account, "new", 3);
  await server.setDown(true);
  try {
    await page.goBack();
    await expect(page.locator("h1")).toHaveText("Home");
    await expect(notes(page)).toHaveCount(60);
    expect(Math.abs((await top(page, "note 22.")) - before)).toBeLessThan(3);
  } finally {
    await server.setDown(false);
  }
  await page.goForward();
  await expect(page.locator("h1")).toHaveText("Note");
  await page.goBack();
  await expect(page.locator("h1")).toHaveText("Home");
  await expect(
    page.getByRole("button", { name: "3 new notes above" }),
  ).toBeVisible();
  await expect(notes(page)).toHaveCount(63);
  expect(Math.abs((await top(page, "note 22.")) - before)).toBeLessThan(3);

  // The link to the page that shows leads to its top.
  await page.getByRole("link", { name: "Timelines" }).click();
  await expect(notes(page).first()).toContainText("new 3.");
  await expect.poll(() => page.evaluate(() => scrollY)).toBe(0);

  // Nothing is left after a logout.
  await openMenu(page);
  await page.getByRole("button", { name: "Log out" }).click();
  await expect(
    page.getByRole("banner").getByRole("link", { name: "Log in" }),
  ).toBeVisible();
  await page.goBack();
  await expect(page).toHaveTitle("Log in - mikao");
  await expect(notes(page)).toHaveCount(0);
  expect(serious(problems)).toEqual([]);
});

test("a thread, with more of it on request", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  let replyId = "";
  for (let i = 1; i <= 5; i++) {
    const more = replyId ? { replyId } : {};
    [replyId = ""] = await addNotes(account, `before ${i}, number`, 1, more);
  }
  const [id = ""] = await addNotes(account, "the note", 1, { replyId });
  const replies = await addNotes(account, "reply", 35, { replyId: id });
  const [nested = ""] = await addNotes(account, "nested", 7, {
    replyId: replies[0] ?? "",
  });
  await addNotes(account, "deeper", 1, { replyId: nested });

  await page.goto(`${account.base}/notes/${id}`);
  await expect(page.locator(".thread-note")).toContainText("the note 1.");
  await expect(note(page, "before 5")).toBeVisible();
  await expect(note(page, "before 1")).toBeHidden();
  await page.getByText("Show 2 earlier notes").click();
  await expect(note(page, "before 1")).toBeVisible();

  await expect(note(page, "nested 3.")).toBeVisible();
  await expect(note(page, "nested 4.")).toHaveCount(0);
  await link(page, "Show more replies").first().click();
  await expect(note(page, "nested 7.")).toBeVisible();
  await link(page, "Show 1 reply").click();
  await expect(note(page, "deeper 1.")).toBeVisible();
  await link(page, "Show more replies").click();
  await expect(note(page, "reply 35.")).toBeVisible();

  // All of this is there again after going back.
  await note(page, "deeper 1.").locator("a:has(time)").click();
  await expect(page.locator(".thread-note")).toContainText("deeper 1.");
  await page.goBack();
  await expect(note(page, "deeper 1.")).toBeVisible();
  await expect(note(page, "reply 35.")).toBeVisible();

  const response = await page.goto(`${account.base}/notes/missing`);
  expect(response?.status()).toBe(404);
  await expect(page.locator("h1")).toHaveText("Not found");
  expect(serious(problems)).toEqual([]);
});

test("a server that fails", async ({ page, misskeys: [server], problems }) => {
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "note", 40);
  await page.goto(`${account.base}/home`);
  await expect(notes(page)).toHaveCount(30);
  const main = page.getByRole("main");
  try {
    await server.fail("notes/timeline", { status: 503 });
    await link(page, "Show older notes").click();
    await expect(main.getByRole("alert")).toContainText("at the moment");
    await expect(notes(page)).toHaveCount(30);
    let response = await page.reload();
    expect(response?.status()).toBe(503);
    await expect(page.locator("h1")).toHaveText("A problem with the server");

    await server.fail("notes/timeline", {
      status: 429,
      code: "RATE_LIMIT_EXCEEDED",
      retryAfter: 600,
    });
    response = await page.reload();
    expect(response?.status()).toBe(429);
    await expect(main.locator("time")).toContainText(/in (9|10) min/);
    await server.fail("notes/timeline");
    await link(page, "Try again").click();
    await expect(notes(page)).toHaveCount(30);

    await server.fail("notes/global-timeline", {
      status: 400,
      code: "GTL_DISABLED",
    });
    await page.getByRole("link", { name: "Global" }).click();
    await expect(page.locator("h1")).toHaveText("This timeline is turned off");
  } finally {
    await server.fail("notes/timeline");
    await server.fail("notes/global-timeline");
  }
  expect(serious(problems)).toEqual([]);
});

test("reading without the script", async ({
  page,
  context,
  browser,
  baseURL,
  rendered,
  misskeys: [server],
}) => {
  test.skip(!rendered, "Without the renderer, the script has to show pages.");
  const [account] = (await start(page, server)) as [Account];
  await addNotes(account, "note", 40);
  const plain = await browser.newContext({
    baseURL: baseURL ?? "",
    javaScriptEnabled: false,
    storageState: await context.storageState(),
  });
  const tab = await plain.newPage();
  await tab.goto(`${account.base}/home`);
  await expect(notes(tab)).toHaveCount(30);
  await link(tab, "Show older notes").click();
  await expect(notes(tab)).toHaveCount(10);
  await link(tab, "Show newer notes").click();
  await expect(notes(tab)).toHaveCount(30);
  await expect(notes(tab).first()).toContainText("note 40.");
  await note(tab, "note 11.").locator("a:has(time)").click();
  await expect(tab.locator(".thread-note")).toContainText("note 11.");
  await plain.close();
});

test("a hashtag leads to the notes with it, which go on", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  const tagged = (name: string, length: number) =>
    server.addNotes(
      ...Array.from({ length }, (_, i) => ({
        by: "uma",
        onlyFor: account.username,
        text: `${name} ${i + 1}. #\u732b`,
      })),
    );
  await tagged("Old", 31);
  await addNotes(account, "Untagged", 1);
  await page.goto(`${account.base}/home`);
  await note(page, "Old 31.").getByRole("link", { name: "#\u732b" }).click();
  await page.waitForURL(`**${account.base}/tags/%E7%8C%AB`);
  await expect(
    page.getByRole("heading", { level: 1, name: "#\u732b" }),
  ).toBeVisible();
  await expect(notes(page)).toHaveCount(30);
  await expect(note(page, "Untagged")).toHaveCount(0);
  await expect(link(page, `Open on ${server.host}`)).toHaveAttribute(
    "href",
    `https://${server.host}/tags/%E7%8C%AB`,
  );
  await press(page, "Show older notes");
  await expect(notes(page)).toHaveCount(31);

  await tagged("New", 1);
  await page.getByRole("link", { name: "Look for notes" }).click();
  await expect(note(page, "New 1.")).toBeVisible();

  await page.goto(`${account.base}/tags/unused`);
  await expect(
    page.getByText("The server knows no notes with this hashtag."),
  ).toBeVisible();
});
