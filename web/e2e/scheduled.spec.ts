import { expect, type Page } from "@playwright/test";

import { mikao } from "./servers";
import { test } from "./test";
import {
  type Account,
  describeFile,
  openFile,
  postsBy,
  serious,
  start,
  text,
} from "./writing";

const zone = "Europe/Berlin";
test.use({ timezoneId: zone });

const schedule = (page: Page, { address }: Account) =>
  page.getByRole("button", { name: `Schedule as ${address}` });
const time = (page: Page) => page.getByLabel("Time", { exact: true });
/** The current minute has not passed yet, so what is due then goes out. */
const thisMinute = () => localTime(new Date());

/** Writes a time by the clocks of the browser. */
function localTime(at: Date): string {
  return at
    .toLocaleString("sv", { timeZone: zone })
    .slice(0, 16)
    .replace(" ", "T");
}

async function write(page: Page, account: Account, what: string, at: string) {
  await page.goto(`${account.base}/compose`);
  await text(page).fill(what);
  await page.getByLabel("Post it later").check();
  await time(page).fill(at);
}

/** What the page of an account's scheduled posts has, by its text. */
const item = (page: Page, what: string) =>
  page.locator(".scheduled > li").filter({ hasText: what });

test("a note is written, changed and posted later", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  const inTwoDays = new Date(Date.now() + 2 * 24 * 60 * 60_000);
  await write(page, account, "for later", localTime(inTwoDays));
  await expect(page.getByRole("main")).toContainText(
    `In your time zone, ${zone}, UTC+0`,
  );
  await page.getByLabel("Attach files").setInputFiles({
    name: "sun.png",
    mimeType: "image/png",
    buffer: Buffer.alloc(10),
  });
  await describeFile(page, "sun.png", "A sun");
  await schedule(page, account).dblclick();
  await expect(page.getByRole("main")).toContainText(
    `Scheduled as ${account.address} for`,
  );
  await page.getByRole("link", { name: "Show all scheduled posts" }).click();
  await expect(page.locator(".scheduled > li")).toHaveCount(1);
  const shown = localTime(inTwoDays).replace("T", " ");
  await expect(item(page, "for later")).toContainText(shown);
  await expect(item(page, "for later")).toContainText("1 file");
  expect(await postsBy(account)).toEqual([]);

  await item(page, "for later").getByRole("link", { name: "Change" }).click();
  await expect(time(page)).toHaveValue(localTime(inTwoDays));
  const dialog = await openFile(page, "sun.png");
  await expect(dialog.getByLabel("Alt text")).toHaveValue("A sun");
  await dialog.getByRole("button", { name: "Done" }).click();
  await text(page).fill("for now");
  await time(page).fill(thisMinute());
  await page
    .getByRole("button", { name: `Save as ${account.address}` })
    .click();
  await expect(page).toHaveTitle(/Scheduled posts/);
  // The page finds out by itself.
  await expect(
    page.getByRole("heading", { name: "Posted in the last days" }),
  ).toBeVisible({ timeout: 45_000 });
  const file = (await server.written()).files.find(
    ({ by }) => by === account.username,
  );
  expect(await postsBy(account)).toMatchObject([
    { text: "for now", fileIds: [file?.id] },
  ]);
  await page.getByRole("link", { name: "Show the note" }).click();
  await expect(page.locator(".thread-note")).toContainText("for now");
  expect(serious(problems)).toEqual([]);
});

/** Finds the next day on which the clocks are changed, in hours by UTC. */
function nextChange(forward: boolean): string {
  const offset = (at: number) => {
    const local = Date.parse(`${localTime(new Date(at))}Z`);
    return local - Math.floor(at / 60_000) * 60_000;
  };
  const hour = 60 * 60_000;
  for (let at = Math.ceil(Date.now() / hour) * hour; ; at += hour) {
    const change = offset(at + hour) - offset(at);
    if (forward ? change > 0 : change < 0) {
      return new Date(at).toISOString().slice(0, 10);
    }
  }
}

test("times that do not exist or exist twice", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await write(page, account, "x", `${nextChange(true)}T02:30`);
  await expect(page.getByRole("main")).toContainText("does not exist");
  await schedule(page, account).click();
  await expect(page.getByRole("alert")).toContainText("does not exist");

  const day = nextChange(false);
  await time(page).fill(`${day}T02:30`);
  await page.getByLabel("The second, UTC+01:00").check();
  const sent = page.waitForRequest((request) => request.method() === "POST");
  await schedule(page, account).click();
  expect((await sent).postDataJSON().at).toBe(`${day}T01:30:00.000Z`);
  await expect(page.getByRole("main")).toContainText("Scheduled as");
  // It is the same one when it is changed.
  await page.getByRole("link", { name: "Show all scheduled posts" }).click();
  await page.getByRole("link", { name: "Change", exact: true }).click();
  await expect(page.getByLabel("The second, UTC+01:00")).toBeChecked();
});

test("posts that were not posted as planned", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  const list = `${account.base}/scheduled`;
  const wait = (what: string) =>
    expect(async () => {
      await page.goto(list);
      await expect(page.getByRole("main")).toContainText(what, {
        timeout: 100,
      });
    }).toPass({ timeout: 30_000 });
  await server.fail("notes/create", {
    status: 500,
    code: "INTERNAL_ERROR",
    after: true,
  });
  try {
    await write(page, account, "perhaps", thisMinute());
    await schedule(page, account).click();
    await expect(page.getByRole("main")).toContainText("Scheduled as");
    await wait("It may have been posted or not.");
    await server.fail("notes/create", {
      status: 400,
      code: "CONTAINS_PROHIBITED_WORDS",
    });
    await write(page, account, "refused", thisMinute());
    await schedule(page, account).click();
    await expect(page.getByRole("main")).toContainText("Scheduled as");
    await wait("does not allow some of the words");
  } finally {
    await server.fail("notes/create");
  }
  // Every page of the account tells.
  await page.goto(`${account.base}/home`);
  await expect(
    page.getByRole("link", { name: "Scheduled 2 not posted as planned" }),
  ).toBeVisible();
  await page.goto(list);
  await item(page, "perhaps")
    .getByRole("button", { name: "It was posted" })
    .click();
  await expect(item(page, "perhaps")).toHaveCount(0);
  await item(page, "refused")
    .getByRole("button", { name: "Send it now" })
    .click();
  await expect(page.getByRole("main")).not.toContainText("some of the words");
  await expect
    .poll(async () => (await postsBy(account)).map(({ text }) => text), {
      timeout: 30_000,
    })
    .toEqual(["perhaps", "refused"]);

  // An account that is disabled keeps its posts, and they can be cancelled.
  await write(page, account, "held", thisMinute());
  mikao("account", "disable", account.address);
  await page.goto(`${account.base}/home`);
  await page.getByRole("link", { name: "Show its scheduled posts" }).click();
  await expect(page.getByRole("main")).toContainText("nothing is posted");
});

test("cancelling, and too late from another tab", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  const later = localTime(new Date(Date.now() + 60 * 60_000));
  await write(page, account, `to cancel ${"long".repeat(100)}`, later);
  await schedule(page, account).click();
  await expect(page.getByRole("main")).toContainText("Scheduled as");
  await page.goto(`${account.base}/scheduled`);
  const other = await context.newPage();
  await other.goto(`${account.base}/scheduled`);
  for (const tab of [page, other]) {
    await tab.setViewportSize({ width: 320, height: 700 });
    await tab.getByRole("button", { name: "Cancel the post" }).click();
    expect(await tab.evaluate(() => document.documentElement.scrollWidth)).toBe(
      320,
    );
    await tab
      .getByRole("alertdialog")
      .getByRole("button", { name: "Cancel the post" })
      .click();
    await expect(tab.getByRole("main")).toContainText("None.");
  }
  await expect(other.getByRole("alert")).toContainText("was canceled");
  expect(await postsBy(account)).toEqual([]);
});
