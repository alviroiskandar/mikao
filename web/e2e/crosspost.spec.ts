import { expect, type Page } from "@playwright/test";

import { test } from "./test";
import {
  type Account,
  describeFile,
  postsBy,
  serious,
  start,
  text,
} from "./writing";

const both = (page: Page) =>
  page.getByRole("button", { name: "Post as 2 accounts" });
/** What the composer says about one of the accounts. */
const about = (page: Page, { address }: Account) =>
  page.locator(`.crosspost-accounts > li[aria-label="${address}"]`);
const details = (page: Page, { address }: Account) =>
  page.getByRole("button", { name: `Details of ${address}` });
const done = (page: Page) => page.locator(".composer > .notice[role=status]");

async function write(
  page: Page,
  account: Account,
  other: Account,
  what: string,
) {
  await page.goto(`${account.base}/compose`);
  await text(page).fill(what);
  await page.getByText("Post from other accounts too").click();
  await page.getByRole("checkbox", { name: other.address }).check();
  await expect(about(page, other)).toContainText(other.address);
  // That of the page has nothing to say, and always posts.
  await expect(about(page, account)).toHaveCount(0);
}

test("two accounts post a note with a file, one in other words", async ({
  page,
  misskeys,
  problems,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await write(page, ali, bo, "ask @uma");
  // Somebody else on the other server, which shows before anything is sent.
  await expect(about(page, bo)).toContainText("Cannot post");
  await expect(about(page, bo)).not.toContainText("names @uma");
  await details(page, bo).click();
  await expect(about(page, bo)).toContainText("names @uma");
  await page
    .getByRole("button", { name: `Another text for ${bo.address}` })
    .click();
  await page.getByLabel("Text for this account").fill("ask around");
  await expect(about(page, bo)).not.toContainText("names @uma");
  await page.getByLabel("Attach files").setInputFiles({
    name: "sun.png",
    mimeType: "image/png",
    buffer: Buffer.alloc(3 << 20, "a"),
  });
  await describeFile(page, "sun.png", "A sun");
  await both(page).dblclick();
  await expect(done(page)).toContainText(ali.address);
  await expect(done(page)).toContainText(bo.address);
  await expect(text(page)).toHaveValue("");
  for (const [account, words] of [
    [ali, "ask @uma"],
    [bo, "ask around"],
  ] as const) {
    const posted = await postsBy(account);
    const { files } = await account.server.written();
    const file = files.find(({ by }) => by === account.username);
    expect(file).toMatchObject({ comment: "A sun", size: 3 << 20 });
    expect(posted).toHaveLength(1);
    expect(posted[0]).toMatchObject({ text: words, fileIds: [file?.id] });
  }
  await done(page).getByRole("link", { name: "Show it" }).last().click();
  await expect(page.locator(".thread-note")).toContainText("ask around");
  await expect(page).toHaveURL(new RegExp(`${bo.base}/notes/`));
  expect(serious(problems)).toEqual([]);
});

test("the list of accounts fits on a phone, open and closed", async ({
  page,
  misskeys,
  problems,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  // mikao remembers the limits of a server, and other tests have asked before.
  await page.route(
    (url) => url.pathname.endsWith(`${bo.address}/composer`),
    async (route) => {
      const response = await route.fetch();
      const json = { ...(await response.json()), textLimit: 3000 };
      await route.fulfill({ response, json });
    },
  );
  await page.setViewportSize({ width: 360, height: 740 });
  await write(page, ali, bo, `:nope: ${"x".repeat(3100)}`);
  const sign = about(page, bo).locator(".sign");
  await expect(sign).toContainText("107 too long");
  const row = await about(page, bo).boundingBox();
  const name = await about(page, bo).getByText(bo.address).boundingBox();
  const at = await sign.boundingBox();
  // It stands below the name, and nothing sticks out.
  expect(at?.y).toBeGreaterThan(name?.y ?? 0);
  expect((at?.x ?? 0) + (at?.width ?? 0)).toBeLessThan(
    (row?.x ?? 0) + (row?.width ?? 0),
  );
  await details(page, bo).click();
  await expect(about(page, bo)).toContainText("this server takes 3000");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    360,
  );
  const button = page.getByRole("button", { name: "Post as 2 accounts" });
  await expect(button).toBeDisabled();
  await page.getByText("Post from other accounts too").click();
  await expect(about(page, bo)).toHaveCount(0);
  await expect(page.locator(".crosspost-faces")).toBeVisible();
  await expect(page.getByRole("main")).toContainText("has a problem");
  await text(page).fill("short");
  await expect(button).toBeEnabled();
  expect(serious(problems)).toEqual([]);
});

test("one server refuses, and is tried again after a reload", async ({
  page,
  misskeys,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await write(page, ali, bo, "partly");
  await bo.server.fail("notes/create", { status: 400, code: "NO_SUCH_THING" });
  try {
    await both(page).click();
    await expect(about(page, bo)).toContainText("Not posted");
  } finally {
    await bo.server.fail("notes/create");
  }
  await expect(about(page, ali)).toContainText("Posted");
  page.on("dialog", (dialog) => dialog.accept());
  await page.reload();
  await expect(about(page, ali)).toContainText("Posted");
  await page.getByRole("button", { name: "Post as the account left" }).click();
  await expect(done(page)).toContainText(bo.address);
  expect(await postsBy(ali)).toHaveLength(1);
  expect(await postsBy(bo)).toHaveLength(1);
});

test("what two accounts posted is deleted together", async ({
  page,
  misskeys,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await write(page, ali, bo, "a mistake");
  // One posts later than the other, which must not tear them apart.
  await bo.server.fail("notes/create", { status: 400, code: "NO_SUCH_THING" });
  try {
    await both(page).click();
    await expect(about(page, bo)).toContainText("Not posted");
  } finally {
    await bo.server.fail("notes/create");
  }
  await page.getByRole("button", { name: "Post as the account left" }).click();
  await expect(done(page)).toContainText(bo.address);
  await done(page).getByRole("link", { name: "Show it" }).last().click();
  const note = page.locator(".thread-note");
  await expect(note).toContainText("a mistake");
  await note.locator(".more-menu > summary").click();
  await note.getByRole("button", { name: "Delete" }).click();
  const question = page.getByRole("alertdialog");
  await expect(
    question.getByRole("checkbox", { name: bo.address }),
  ).toBeDisabled();
  await expect(
    question.getByRole("checkbox", { name: ali.address }),
  ).toBeChecked();
  await ali.server.fail("notes/delete", { status: 400, code: "NOT_NOW" });
  try {
    await question.getByRole("button", { name: "Delete 2 notes" }).click();
    await expect(question).toContainText("It was not deleted.");
  } finally {
    await ali.server.fail("notes/delete");
  }
  await expect(question).toContainText("Deleted.");
  await question.getByRole("button", { name: "Delete" }).click();
  await expect(question).toHaveCount(0);
  await expect(page.getByRole("main")).toContainText("It was deleted.");
  for (const account of [ali, bo]) {
    await page.goto(`${account.base}/`);
    await expect(page.getByRole("main")).toBeVisible();
    await expect(page.getByText("a mistake")).toHaveCount(0);
  }
});

test("the tab goes while mikao posts", async ({ page, context, misskeys }) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await write(page, ali, bo, "gone");
  // The answer never arrives.
  await page.route("**/me/crossposts", async (route) => {
    await route.fetch();
    await route.abort();
  });
  const asked = page.waitForRequest("**/me/crossposts");
  await both(page).click();
  await asked;
  await expect(page.getByRole("main")).toContainText("There was no answer");
  await page.close();
  // It has been posted, and another tab finds that out without sending it.
  const other = await context.newPage();
  await other.goto(`${ali.base}/compose`);
  await expect(done(other)).toContainText(bo.address);
  await expect(text(other)).toHaveValue("");
  expect(await postsBy(ali)).toHaveLength(1);
  expect(await postsBy(bo)).toHaveLength(1);
});

test("a saved choice is there for every account in it", async ({
  page,
  misskeys,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await write(page, ali, bo, "x");
  await page.getByRole("button", { name: "Save this choice" }).click();
  await expect(page.getByLabel("Save this choice as")).toBeFocused();
  await page.getByLabel("Save this choice as").fill("News");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page.getByRole("button", { name: "News (2)" })).toBeVisible();
  await text(page).fill("");
  await page.goto(`${bo.base}/compose`);
  await text(page).fill("from the other side");
  await page.getByText("Post from other accounts too").click();
  await page.getByRole("button", { name: "News (2)" }).click();
  await both(page).click();
  await expect(done(page)).toContainText(ali.address);
  expect(await postsBy(ali)).toMatchObject([{ text: "from the other side" }]);
  await page.getByRole("button", { name: "Delete the choice News" }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Delete" })
    .click();
  await expect(page.getByRole("button", { name: "News (2)" })).toHaveCount(0);
});

test("posts for later are changed and cancelled together", async ({
  page,
  misskeys,
  problems,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await write(page, ali, bo, "for later");
  await page.getByLabel("Post it later").check();
  await page
    .getByLabel("Time", { exact: true })
    .fill(new Date(Date.now() + 2 * 86_400_000).toISOString().slice(0, 16));
  await page.getByRole("button", { name: "Schedule as 2 accounts" }).click();
  await expect(done(page)).toContainText("Scheduled.");
  await done(page).getByRole("link", { name: "Show it" }).first().click();
  const items = page.locator(".scheduled > li");
  await expect(items).toContainText(bo.address);
  await page.getByRole("link", { name: "Change all 2" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(
    "Change posts of several accounts",
  );
  await text(page).fill("changed");
  await page
    .getByRole("button", { name: /^Save as .* and the others$/ })
    .click();
  await expect(items).toContainText("changed");
  await page.goto(`${bo.base}/scheduled`);
  await expect(items).toContainText("changed");
  await page.getByRole("button", { name: "Cancel all 2" }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Cancel all 2" })
    .click();
  await expect(items).toHaveCount(0);
  await page.goto(`${ali.base}/scheduled`);
  await expect(items).toHaveCount(0);
  expect(serious(problems)).toEqual([]);
});
