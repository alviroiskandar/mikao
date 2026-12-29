import { type BrowserContext, expect, type Page } from "@playwright/test";

import { arrange, column } from "./arrange";
import { addUser, connect, type Misskey } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";
const permissions = [
  "read:account",
  "read:notifications",
  "write:notifications",
  "write:reactions",
  "write:notes",
];

interface Account {
  address: string;
  username: string;
  server: Misskey;
}

let users = 0;

async function logIn(page: Page, user: string) {
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL((url) => url.pathname !== "/login");
}

/** Logs in a new user with two accounts on one server and one on another. */
async function start(page: Page, [one, two]: [Misskey, Misskey]) {
  const user = addUser(password);
  const n = ++users;
  const made: Account[] = [];
  for (const [server, username] of [
    [one, `left${n}`],
    [one, `right${n}`],
    [two, `far${n}`],
  ] as const) {
    connect(user, server.url, await server.addKey(username, ...permissions));
    await server.setStreaming(true);
    made.push({ server, username, address: `${username}@${server.host}` });
  }
  await one.forgetNotes();
  await two.forgetNotes();
  await logIn(page, user);
  return { user, accounts: made as [Account, Account, Account] };
}

const order = (page: Page) =>
  page
    .locator("[data-column]")
    .evaluateAll((all) =>
      all.map((element) => (element as HTMLElement).dataset.column),
    );
const isLive = (page: Page, id: string) =>
  expect(column(page, id)).toContainText("appear by themselves");
const wait = (page: Page, time: number) => page.waitForTimeout(time);
const stored = async (context: BrowserContext) =>
  (await context.request.get("/api/v1/me/columns")).json();

/** Whether something is wider than its column. */
const overflowing = (page: Page) =>
  page
    .locator(".column-scroller")
    .evaluateAll(
      (all) => all.filter((e) => e.scrollWidth > e.clientWidth + 1).length,
    );

test.afterEach(async ({ misskeys }) => {
  // Tests of other files share the servers, and expect no streams.
  for (const server of misskeys) await server.setStreaming(false);
});

test("advanced mode begins empty and gets columns", async ({
  page,
  context,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left, , far] = accounts;
  await left.server.addNotes({ by: "uma", text: "Hello from the left." });
  await far.server.addNotes({ by: "uma", text: "Hello from afar." });
  await openMenu(page);
  await page.getByText("Advanced", { exact: true }).click();
  await page.waitForURL("/columns");
  await expect(page.getByRole("main")).toContainText("side by side");

  for (const { address } of [left, far]) {
    await page
      .getByRole("main")
      .getByRole("button", { name: "Add a column" })
      .last()
      .click();
    const form = page.getByRole("navigation", { name: "Add a column" });
    await form.getByLabel("Account").selectOption({ label: address });
    await form.getByLabel("Shows").selectOption("Local");
    await form.getByRole("button", { name: "Add", exact: true }).click();
    await expect(form).toBeHidden();
    await expect(
      page.getByRole("region", { name: `Local of ${address}` }),
    ).toContainText("Hello from");
  }
  await expect.poll(async () => (await stored(context)).places.length).toBe(2);

  // The browser stays in this mode, and the pages of accounts are there.
  await page.goto("/");
  await page.waitForURL("/columns");
  await expect(
    page.getByRole("region", { name: `Local of ${far.address}` }),
  ).toContainText("Hello from afar.");
  await page.goto(`/a/${left.address}/home`);
  await expect(page.getByRole("heading", { name: "Home" })).toBeVisible();
  await openMenu(page);
  await page.getByText("Simple", { exact: true }).click();
  await page.waitForURL("/");
  await expect(
    page.getByRole("heading", { name: "Your accounts" }),
  ).toBeVisible();
  expect(problems).toEqual([]);
});

test("columns are live, through one stream for each account", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left, right] = accounts;
  await arrange(page, "a:0:home", "b:0:notifications", "c:1:home");
  const opened = async () => {
    const both = [left, right].map(async ({ server, username }) => {
      return (await server.streams(username)).opened;
    });
    return Promise.all(both);
  };
  expect(await opened()).toEqual([0, 0]);
  await page.setViewportSize({ width: 1600, height: 800 });
  await page.goto("/columns");
  for (const id of ["a", "b", "c"]) await isLive(page, id);
  expect(await opened()).toEqual([1, 1]);

  await left.server.addNotes(
    { by: "uma", onlyFor: left.username, text: "For the left one." },
    { by: "uma", onlyFor: right.username, text: "For the right one." },
  );
  await expect(column(page, "a")).toContainText("For the left one.");
  await expect(column(page, "c")).toContainText("For the right one.");
  await expect(column(page, "a")).not.toContainText("For the right one.");

  // What one does there is done with the account of the column.
  const note = column(page, "c").locator("[data-anchor]").first();
  await note.getByRole("button", { name: "Reply" }).click();
  await expect(note.getByRole("dialog")).toContainText(right.address);
  await note.getByPlaceholder("What do you want to say?").fill("An answer.");
  await note.getByRole("button", { name: `as ${right.address}` }).click();
  await expect(note).toContainText(`Posted as ${right.address}`);
  const { posts } = await left.server.written();
  expect(posts.at(-1)).toMatchObject({ by: right.username });
  expect(problems).toEqual([]);
});

test("notifications are read once somebody does something there", async ({
  page,
  misskeys,
}) => {
  const { accounts } = await start(page, misskeys);
  const [{ server, username }] = accounts;
  await server.notify({ for: username, type: "follow", by: "uma" });
  await arrange(page, "a:0:notifications", "b:1:home");
  await page.goto("/columns");
  await expect(column(page, "a")).toContainText("followed you");
  await column(page, "b").getByLabel("Content").click();
  await wait(page, 2_500);
  expect(await server.unread(username)).toBe(1);
  await column(page, "a").getByLabel("Content").click();
  await expect.poll(() => server.unread(username)).toBe(0);
});

test("one goes on and back in each column", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left] = accounts;
  const notes = Array.from({ length: 25 }, (_, i) => `Note number ${i}.`);
  await left.server.addNotes(...notes.map((text) => ({ by: "uma", text })));
  await arrange(page, "a:0:local", "b:1:local");
  await page.goto("/columns");
  const [a, b] = [column(page, "a"), column(page, "b")];
  const old = a.locator("[data-anchor]").filter({ hasText: "Note number 5." });
  await old.scrollIntoViewIfNeeded();
  const top = (await old.boundingBox())?.y ?? 0;
  await old.locator("a:has(time)").first().click();
  await expect(a.getByRole("heading", { name: "Replies" })).toBeVisible();
  await b.locator("a:has(time)").first().click();
  await expect(b.getByRole("heading", { name: "Replies" })).toBeVisible();
  await expect(page).toHaveURL("/columns");

  // It is kept while the document is loaded again.
  await page.reload();
  await expect(a.getByRole("heading", { name: "Replies" })).toBeVisible();
  await page.goBack();
  await expect(b).toContainText("Note number 24.");
  await expect(a.getByRole("heading", { name: "Replies" })).toBeVisible();
  await a.getByRole("button", { name: "Back in this column" }).click();
  await expect(a).toContainText("Note number 24.");

  // Without that, the place in the list is restored, too.
  await old.scrollIntoViewIfNeeded();
  const now = (await old.boundingBox())?.y ?? 0;
  await old.locator("a:has(time)").first().click();
  await expect(a.getByRole("heading", { name: "Replies" })).toBeVisible();
  await a.getByRole("button", { name: "Back in this column" }).click();
  await expect
    .poll(async () => Math.abs(((await old.boundingBox())?.y ?? 0) - now))
    .toBeLessThan(3);
  expect(top).toBeGreaterThan(0);
  expect(problems).toEqual([]);
});

test("a column posts with its own account first, and with others", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left, right, far] = accounts;
  await arrange(page, "a:0:home", "b:1:home", "c:2:home");
  await page.setViewportSize({ width: 1600, height: 800 });
  await page.goto("/columns");
  for (const id of ["a", "b", "c"]) await isLive(page, id);
  const own = column(page, "b");
  await own.getByRole("button", { name: /^Write as/ }).click();
  await own.getByLabel("Text", { exact: true }).fill("From a column");
  await own.getByText("Post from other accounts too").click();
  await expect(own.getByRole("checkbox", { name: right.address })).toHaveCount(
    0,
  );
  await own.getByRole("checkbox", { name: far.address }).check();
  const targets = own.locator(".crosspost-targets > li");
  await expect(targets).toHaveCount(2);
  await expect(targets.first()).toContainText(right.address);
  await expect(targets.last()).toContainText(far.address);
  expect(await overflowing(page)).toBe(0);
  await own.getByRole("button", { name: "Post as 2 accounts" }).click();
  await expect(own.locator(".composer > .notice[role=status]")).toContainText(
    far.address,
  );
  for (const [{ server, username }, count] of [
    [left, 0],
    [right, 1],
    [far, 1],
  ] as const) {
    const { posts } = await server.written();
    const made = posts.filter(({ by }) => by === username);
    expect(made).toHaveLength(count);
  }
  // Nothing of it is in the other columns but the note itself.
  await expect(column(page, "a").locator(".composer")).toHaveCount(0);
  expect(problems).toEqual([]);
});

test("a note is deleted from the column of another account", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left, , far] = accounts;
  const [original = ""] = await far.server.addNotes({
    by: far.username,
    text: "Written afar",
  });
  // What the other server has of it. Names there are under another domain.
  await left.server.addNotes({
    by: far.username,
    host: "short.example",
    text: "A copy of it",
    more: { uri: `${far.server.url}/notes/${original}` },
  });
  await arrange(page, "a:0:home", "b:1:home", "c:2:home");
  await page.setViewportSize({ width: 1600, height: 800 });
  await page.goto("/columns");
  const [copy, same, own] = [
    column(page, "a").getByText("A copy of it"),
    column(page, "b").getByText("A copy of it"),
    column(page, "c").getByText("Written afar"),
  ];
  for (const text of [copy, same, own]) await expect(text).toBeVisible();
  const note = column(page, "a").locator("[data-anchor]").first();
  await note.locator(".more-menu > summary").click();
  await note.getByRole("button", { name: "Delete" }).click();
  const question = page.getByRole("alertdialog");
  await expect(question).toContainText(`Delete this note of ${far.address}?`);
  await expect(question).toContainText("Written afar");
  await question.getByRole("button", { name: "Delete" }).click();
  await expect(question).toHaveCount(0);
  for (const text of [copy, same, own]) await expect(text).toHaveCount(0);
  // It is gone, and not only from these pages.
  await page.reload();
  await expect(copy).toBeVisible();
  await expect(own).toHaveCount(0);
  expect(problems).toEqual([]);
});

test("columns are moved and resized with mouse and keyboard", async ({
  page,
  context,
  misskeys,
  problems,
}) => {
  await start(page, misskeys);
  await arrange(page, "a:0:home", "b:1:home", "c:2:home");
  await page.setViewportSize({ width: 1600, height: 800 });
  await page.goto("/columns");
  for (const id of ["a", "b", "c"]) await isLive(page, id);

  // A text that is being written goes along.
  await column(page, "a")
    .getByRole("button", { name: /^Write as/ })
    .click();
  const text = column(page, "a").getByRole("textbox").first();
  await text.fill("Half a sentence");

  const drag = async (id: string, onto: string, x: number, y: number) => {
    const handle = column(page, id).getByRole("button", {
      name: /^Move the column/,
    });
    const from = await handle.boundingBox();
    const to = await column(page, onto).boundingBox();
    if (!from || !to) throw new Error("not on the screen");
    await page.mouse.move(from.x + 10, from.y + 20);
    await page.mouse.down();
    await page.mouse.move(from.x + 40, from.y + 40, { steps: 3 });
    await page.mouse.move(to.x + to.width * x, to.y + to.height * y, {
      steps: 5,
    });
    await page.mouse.up();
  };
  await drag("a", "c", 0.95, 0.5);
  await expect.poll(() => order(page)).toEqual(["b", "c", "a"]);
  await expect(text).toHaveValue("Half a sentence");
  await drag("a", "b", 0.5, 0.9);
  await expect.poll(() => order(page)).toEqual(["b", "a", "c"]);
  await expect(text).toHaveValue("Half a sentence");
  const shares = async () =>
    (await stored(context)).places.map(
      ({ columns }: { columns: { id: string; share: number }[] }) =>
        columns.map(({ id, share }) => `${id}${share}`).join(),
    );
  await expect.poll(shares).toEqual(["b6,a6", "c12"]);

  const width = page.getByRole("separator", { name: /^Width/ }).first();
  const box = await width.boundingBox();
  if (!box) throw new Error("no divider");
  await page.mouse.move(box.x + 3, box.y + 200);
  await page.mouse.down();
  await page.mouse.move(box.x + 103, box.y + 200, { steps: 5 });
  await page.mouse.up();
  await expect(width).toHaveAttribute("aria-valuenow", "440");
  await width.focus();
  await page.keyboard.press("ArrowLeft");
  await expect(width).toHaveAttribute("aria-valuenow", "420");
  const height = page.getByRole("separator", { name: /^Height/ });
  await height.focus();
  await page.keyboard.press("ArrowDown");
  await expect.poll(shares).toEqual(["b7,a5", "c12"]);
  const place = column(page, "b").locator("..");
  await expect.poll(async () => (await place.boundingBox())?.width).toBe(420);

  // The document comes with these sizes, before the script has run.
  await page.reload({ waitUntil: "commit" });
  await expect.poll(async () => (await place.boundingBox())?.width).toBe(420);
  expect(problems).toEqual([]);
});

test("columns are moved and resized by touch", async ({
  browser,
  page,
  misskeys,
  baseURL,
}) => {
  await start(page, misskeys);
  await arrange(page, "a:0:home", "b:1:home");
  const context = await browser.newContext({
    storageState: await page.context().storageState(),
    viewport: { width: 1000, height: 800 },
    hasTouch: true,
    ...(baseURL && { baseURL }),
  });
  const tablet = await context.newPage();
  await tablet.goto("/columns");
  await isLive(tablet, "a");
  const touch = await context.newCDPSession(tablet);
  const swipe = async (from: [number, number], to: [number, number]) => {
    const send = (type: string, points: [number, number][]) =>
      touch.send("Input.dispatchTouchEvent", {
        type: type as "touchStart",
        touchPoints: points.map(([x, y]) => ({ x, y })),
      });
    await send("touchStart", [from]);
    for (let i = 1; i <= 8; i++) {
      const at = (n: 0 | 1) => from[n] + ((to[n] - from[n]) * i) / 8;
      await send("touchMove", [[at(0), at(1)]]);
    }
    await send("touchEnd", []);
  };
  const divider = tablet.getByRole("separator").first();
  const box = await divider.boundingBox();
  if (!box) throw new Error("no divider");
  // A finger is not exact.
  await swipe([box.x - 3, box.y + 300], [box.x + 77, box.y + 300]);
  await expect(divider).toHaveAttribute("aria-valuenow", "420");
  const handle = await column(tablet, "b")
    .getByRole("button", { name: /^Move the column/ })
    .boundingBox();
  if (!handle) throw new Error("no handle");
  await swipe([handle.x + 14, handle.y + 20], [20, 400]);
  await expect.poll(() => order(tablet)).toEqual(["b", "a"]);
  await context.close();
});

test("profiles in two columns act with their own accounts", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left, right] = accounts;
  await arrange(page, "a:0:home", "b:1:home");
  await left.server.addNotes({ by: "uma", text: "Hello." });
  await page.setViewportSize({ width: 1600, height: 800 });
  await page.goto("/columns");
  for (const id of ["a", "b"]) {
    await column(page, id).locator('a[href$="/users/uma"]').first().click();
    await expect(
      column(page, id).getByRole("button", { name: "Follow", exact: true }),
    ).toBeVisible();
  }
  const ids = await page
    .locator("[id]")
    .evaluateAll((all) => all.map(({ id }) => id));
  expect(ids.filter((id, i) => ids.indexOf(id) !== i)).toEqual([]);
  await expect(column(page, "a")).toContainText(`seen by ${left.username}`);
  await expect(column(page, "b")).toContainText(`seen by ${right.username}`);
  expect(problems).toEqual([]);
});

test("two tabs that change the columns keep each other's changes", async ({
  page,
  context,
  misskeys,
}) => {
  await start(page, misskeys);
  await arrange(page, "a:0:home", "b:1:home", "c:2:home");
  await page.setViewportSize({ width: 1600, height: 800 });
  await page.goto("/columns");
  const other = await context.newPage();
  await other.setViewportSize({ width: 1600, height: 800 });
  await other.goto("/columns");
  const removed = async (tab: Page, id: string) => {
    await column(tab, id)
      .getByRole("button", { name: /^Menu of the column/ })
      .click();
    await tab.getByRole("button", { name: "Remove the column" }).click();
    await expect(column(tab, id)).toHaveCount(0);
  };
  await removed(page, "a");
  await expect.poll(async () => (await stored(context)).version).toBe(2);
  await removed(other, "c");
  await expect.poll(() => order(other)).toEqual(["b"]);
  await expect.poll(async () => (await stored(context)).places.length).toBe(1);
  await other.close();
});

/** Has pages answer only once the returned function is called. */
async function holdPages(page: Page) {
  let release = () => {};
  const held = new Promise<void>((done) => {
    release = done;
  });
  await page.route("**/api/v1/pages/a/**", async (route) => {
    await held;
    await route.continue().catch(() => {});
  });
  return release;
}

test("columns and simple mode go on with the same pages", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left] = accounts;
  const texts = Array.from({ length: 25 }, (_, i) => `Note number ${i}.`);
  await left.server.addNotes(...texts.map((text) => ({ by: "uma", text })));
  await arrange(page, "a:0:local");
  await page.goto("/columns");
  await isLive(page, "a");
  // The place goes by the first note on the screen: those in a column are
  // higher, so that not all of the others fit.
  const first = () =>
    page.evaluate(() => {
      const scroller = document.querySelector(".column-scroller");
      const top = scroller?.getBoundingClientRect().top ?? 0;
      return Array.from(document.querySelectorAll("[data-anchor]")).find(
        (element) => element.getBoundingClientRect().bottom > top + 1,
      )?.textContent;
    });
  await column(page, "a")
    .locator(".column-scroller")
    .evaluate((scroller) => scroller.scrollTo(0, 1_200));
  const place = /Note number \d+\./.exec((await first()) ?? "")?.[0] ?? "none";
  expect(place).not.toBe("none");
  expect(place).not.toBe("Note number 24.");

  const release = await holdPages(page);
  await column(page, "a")
    .getByRole("button", { name: /^Menu of the column/ })
    .click();
  await page.getByRole("link", { name: "Open as a page" }).click();
  await page.waitForURL(`/a/${left.address}/local`);
  await expect.poll(first).toContain(place);
  await page.goBack();
  await page.waitForURL("/columns");
  await expect.poll(first).toContain(place);
  release();
  await isLive(page, "a");
  await expect.poll(first).toContain(place);

  // The same after a page that has nothing to do with them.
  await page.locator(".open-menu").click();
  await page
    .getByRole("link", { name: "Your connections", exact: true })
    .click();
  await page.waitForURL("/settings/connections");
  await expect(page.locator("h1")).toHaveText("Your connections");
  await page.goBack();
  await expect(
    column(page, "a").locator("[data-anchor]").first(),
  ).toBeAttached();
  await expect.poll(first).toContain(place);
  expect(problems).toEqual([]);
});

test("a logout in another tab takes away what columns show", async ({
  page,
  context,
  misskeys,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left] = accounts;
  await left.server.addNotes({ by: "uma", text: "Private." });
  await arrange(page, "a:0:local", "b:1:local");
  await page.goto("/columns");
  await isLive(page, "a");
  await isLive(page, "b");
  await column(page, "a").locator("a:has(time)").first().click();
  await expect(
    column(page, "a").getByRole("heading", { name: "Replies" }),
  ).toBeVisible();

  const other = await context.newPage();
  await other.goto("/accounts");
  await openMenu(other);
  await other.getByRole("button", { name: "Log out" }).click();
  await expect(
    other.getByRole("banner").getByRole("link", { name: "Log in" }),
  ).toBeVisible();
  await expect(page.getByText("Private.")).toHaveCount(0);
  for (const id of ["a", "b"]) {
    await expect(column(page, id)).toContainText("You have been logged out");
  }
  await column(page, "a")
    .getByRole("button", { name: "Back in this column" })
    .click();
  await wait(page, 500);
  await expect(page.getByText("Private.")).toHaveCount(0);
  await column(page, "b").getByRole("button", { name: "Load again" }).click();
  await expect(page).toHaveTitle("Log in - mikao");
});

test("a quiet account has no stream", async ({ page, misskeys }) => {
  const { accounts } = await start(page, misskeys);
  const [, , far] = accounts;
  await arrange(page, "a:2:local");
  await page.goto("/columns");
  await isLive(page, "a");
  await column(page, "a")
    .getByRole("button", { name: /^Menu of the column/ })
    .click();
  await page.getByLabel(`Live updates of ${far.address}`).uncheck();
  await page.keyboard.press("Escape");
  const refresh = column(page, "a").getByRole("link", {
    name: "Look for notes",
  });
  await expect(column(page, "a")).not.toContainText("appear by themselves");
  await page.reload();
  await expect(refresh).toBeVisible();
  await wait(page, 1_500);
  await expect(column(page, "a")).not.toContainText("appear by themselves");
  await far.server.addNotes({ by: "uma", text: "Nobody told." });
  await refresh.click();
  await expect(column(page, "a")).toContainText("Nobody told.");
});

test("a small screen shows one column at a time", async ({
  page,
  misskeys,
  problems,
}) => {
  const { accounts } = await start(page, misskeys);
  const [left, , far] = accounts;
  await left.server.addNotes({
    by: "uma",
    text: `A long word: ${"x".repeat(90)}`,
  });
  await arrange(page, "a:0:local,b:1:notifications", "c:2:home");
  await far.server.calls();
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto("/columns");
  await expect(column(page, "a")).toContainText("A long word");
  expect((await column(page, "a").boundingBox())?.width).toBe(360);
  await expect(column(page, "b")).not.toBeInViewport();
  await expect(page.getByRole("separator").first()).toBeHidden();
  // What nobody has looked at has asked no server.
  expect(await far.server.calls()).not.toContain("notes/timeline");
  const strip = page.getByRole("navigation", { name: "Your columns" });
  await strip.getByRole("button", { name: `Home of ${far.address}` }).click();
  await expect(column(page, "c")).toBeInViewport({ ratio: 0.9 });
  await isLive(page, "c");
  await expect(
    strip.getByRole("button", { name: `Home of ${far.address}` }),
  ).toHaveAttribute("aria-current", "true");
  expect(await overflowing(page)).toBe(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    360,
  );
  expect(problems).toEqual([]);
});

test("without the script, columns lead to the pages", async ({
  browser,
  page,
  misskeys,
  rendered,
  baseURL,
}) => {
  test.skip(!rendered, "nothing shows without both");
  const { user, accounts } = await start(page, misskeys);
  const [left] = accounts;
  await arrange(page, "a:0:home", "b:1:notifications");
  const state = await page.context().storageState();
  const context = await browser.newContext({
    javaScriptEnabled: false,
    storageState: state,
    ...(baseURL && { baseURL }),
  });
  const plain = await context.newPage();
  await plain.goto("/columns");
  await expect(column(plain, "a")).toContainText(left.address);
  await column(plain, "a").getByRole("link", { name: "Open Home" }).click();
  await expect(plain).toHaveURL(`/a/${left.address}/home`);
  expect(user).not.toBe("");
  await context.close();
});
