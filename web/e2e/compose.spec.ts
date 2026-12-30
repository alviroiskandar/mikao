import { expect, type Page } from "@playwright/test";

import { openMenu, test } from "./test";
import {
  type Account,
  describeFile,
  openFile,
  postsBy,
  serious,
  start,
  text,
  thousandsOfEmoji,
} from "./writing";

const post = (page: Page, { address }: Account) =>
  page.getByRole("button", { name: `Post as ${address}` });

test("a reply with an attachment", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  const [id = ""] = await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "What does the sun look like?",
  });
  await page.goto(`${account.base}/home`);
  const note = page.locator("[data-anchor]").filter({ hasText: "the sun" });
  await note.getByRole("button", { name: "Reply" }).click();
  await expect(note.locator("form")).toContainText(
    `Reply as ${account.address}`,
  );
  await expect(note.locator("form")).toContainText("Goes to @uma.");
  await expect(text(page)).toBeFocused();
  await text(page).fill("Like this.");
  // Large enough to need several reads on the way.
  const size = 3 << 20;
  await page.getByLabel("Attach files").setInputFiles({
    name: "太陽.png",
    mimeType: "image/png",
    buffer: Buffer.alloc(size, "a"),
  });
  await describeFile(page, "太陽.png", "A sun");
  const dialog = await openFile(page, "太陽.png");
  await dialog.getByLabel(/^Sensitive/).check();
  await dialog.getByRole("button", { name: "Done" }).click();
  await post(page, account).click();
  await expect(note.getByRole("status")).toContainText(
    `Posted as ${account.address}.`,
  );

  const [posted] = await postsBy(account);
  const file = (await server.written()).files.find(
    ({ by }) => by === account.username,
  );
  expect(posted).toMatchObject({
    text: "Like this.",
    replyId: id,
    fileIds: [file?.id],
    // Like the note that it replies to.
    visibility: "specified",
  });
  expect(file).toMatchObject({
    name: "太陽.png",
    comment: "A sun",
    sensitive: true,
    size,
  });
  await note.getByRole("link", { name: "Show it" }).click();
  await expect(page.locator(".thread-note")).toContainText("Like this.");
  await expect(page.locator(".thread-note")).toContainText("sensitive", {
    ignoreCase: true,
  });
  expect(serious(problems)).toEqual([]);
});

test("a formula, whose script loads only with the first one", async ({
  page,
  misskeys: [server],
  problems,
  rendered,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: String.raw`So \(\frac{a}{b}\) is it.`,
  });
  const scripts: string[] = [];
  page.on("request", (request) => {
    if (/latex-.*\.js/.test(request.url())) scripts.push(request.url());
  });
  await page.goto(`${account.base}/scheduled`);
  await page.waitForLoadState("networkidle");
  expect(scripts).toEqual([]);

  // In the page that is open, and in a document that comes with it.
  await page
    .getByRole("navigation", { name: "This account" })
    .getByRole("link", { name: "Timelines" })
    .click();
  const fraction = page
    .locator("[data-anchor]")
    .filter({ hasText: "is it." })
    .locator("math mfrac");
  await expect(fraction).toBeVisible();
  expect(scripts).toHaveLength(1);
  await page.reload();
  await expect(fraction).toBeVisible();
  await expect
    .poll(() =>
      page.evaluate(() => document.fonts.check('16px "STIX Two Math"')),
    )
    .toBe(true);
  if (rendered) {
    const html = await (await page.request.get(page.url())).text();
    expect(html).toContain("<mfrac>");
  }
  expect(serious(problems)).toEqual([]);
});

test("a formula shows its source if the script for it does not load", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: String.raw`So \(\frac{a}{b}\) is it.`,
  });
  await page.route(/latex-.*\.js/, (route) => route.abort());
  await page.goto(`${account.base}/home`);
  const note = page.locator("[data-anchor]").filter({ hasText: "is it." });
  await expect(note).toContainText(String.raw`So \frac{a}{b} is it.`);
  await expect(note.locator("math")).toHaveCount(0);
  // The page works all the same.
  await note.getByRole("button", { name: "React" }).click();
  await expect(note.getByLabel("Search")).toBeVisible();
});

test("two accounts in two tabs post separately", async ({
  page,
  context,
  misskeys,
  problems,
}) => {
  const [alice, bob] = (await start(page, ...misskeys)) as [Account, Account];
  const other = await context.newPage();
  const tabs = [
    [page, alice, bob],
    [other, bob, alice],
  ] as const;
  for (const [tab, mine] of tabs) {
    await tab.goto(`${mine.base}/compose`);
    await text(tab).fill(`from ${mine.username}`);
  }
  // Each keeps a draft of its own.
  for (const [tab, mine, theirs] of tabs) {
    tab.on("dialog", (dialog) => dialog.accept());
    await tab.reload();
    await expect(text(tab)).toHaveValue(`from ${mine.username}`);
    await expect(tab.getByRole("main")).not.toContainText(theirs.address);
  }
  for (const [tab, mine] of tabs) await post(tab, mine).click();
  for (const [tab, mine] of tabs) {
    await expect(tab.getByRole("main")).toContainText(
      `Posted as ${mine.address}.`,
    );
    expect(await postsBy(mine)).toMatchObject([
      { text: `from ${mine.username}` },
    ]);
  }
  expect(serious(problems)).toEqual([]);
});

test("a double click posts once, and so does a repeated request", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/compose`);
  await text(page).fill("once");
  const sent = page.waitForRequest((request) => request.method() === "POST");
  await post(page, account).dblclick();
  await expect(page.getByRole("main")).toContainText("Posted as");
  const request = await sent;
  // As a proxy might, or a browser after a lost connection.
  const again = await page.evaluate(
    async ([url, headers, body]) => {
      const answers = [1, 2, 3].map(() =>
        fetch(url, { method: "POST", headers, body }),
      );
      return (await Promise.all(answers)).map(({ status }) => status);
    },
    [
      request.url(),
      {
        "Content-Type": "application/json",
        "Mikao-Connection": request.headers()["mikao-connection"] ?? "",
      },
      request.postData() ?? "",
    ] as const,
  );
  expect(again).toEqual([201, 201, 201]);
  expect(await postsBy(account)).toHaveLength(1);
});

test("nobody knows whether the note was posted", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/compose`);
  await text(page).fill("perhaps");
  await server.fail("notes/create", {
    status: 500,
    code: "INTERNAL_ERROR",
    after: true,
  });
  try {
    await post(page, account).click();
    await expect(page.getByRole("main")).toContainText(
      "This may have been posted or not.",
    );
  } finally {
    await server.fail("notes/create");
  }
  await expect(post(page, account)).toHaveCount(0);
  await expect(text(page)).toHaveValue("perhaps");
  // The way to look, in a tab of its own.
  const opened = page.waitForEvent("popup");
  await page.getByRole("link", { name: "your home timeline" }).click();
  await expect((await opened).getByRole("main")).toContainText("perhaps");
  await page.getByRole("button", { name: "It was posted" }).click();
  await expect(text(page)).toHaveValue("");
  expect(await postsBy(account)).toHaveLength(1);
});

test("the answer gets lost on the way to the browser", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/compose`);
  await text(page).fill("lost");
  await page.route("**/notes", async (route) => {
    await route.fetch();
    await route.abort();
  });
  await post(page, account).click();
  await expect(page.getByRole("main")).toContainText("only once");
  await page.unroute("**/notes");
  await post(page, account).click();
  await expect(page.getByRole("main")).toContainText("Posted as");
  expect(await postsBy(account)).toHaveLength(1);
});

test("unsent text warns, and a logout deletes it", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/compose`);
  await text(page).fill("a draft");
  const asked: string[] = [];
  let accept = false;
  page.on("dialog", async (dialog) => {
    asked.push(dialog.type());
    await (accept ? dialog.accept() : dialog.dismiss());
  });
  await page.getByRole("link", { name: "Timelines" }).click();
  expect(asked).toEqual(["confirm"]);
  await expect(text(page)).toHaveValue("a draft");
  // Going away for good.
  await page.close({ runBeforeUnload: true });
  await expect.poll(() => asked).toEqual(["confirm", "beforeunload"]);

  accept = true;
  const other = await context.newPage();
  other.on("dialog", (dialog) => dialog.accept());
  await other.goto("/");
  await openMenu(other);
  await other.getByRole("button", { name: "Log out" }).click();
  await expect(
    other.getByRole("banner").getByRole("link", { name: "Log in" }),
  ).toBeVisible();
  const kept = () => other.evaluate(() => Object.keys(localStorage));
  expect(await kept()).toEqual([]);
  // The tab that still has the text does not write it down again.
  await text(page).fill("a draft, and more");
  expect(await kept()).toEqual([]);
  await post(page, account).click();
  await expect(page.getByRole("main")).toContainText("Nothing was posted.");
  await expect(text(page)).toHaveValue("a draft, and more");
  expect(await postsBy(account)).toEqual([]);
});

test("uploads show how far they are, and can be cancelled", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.setLimits(3000, 8 << 20);
  await page.goto(`${account.base}/compose`);
  const file = (name: string, size: number) => ({
    name,
    mimeType: "image/png",
    buffer: Buffer.alloc(size),
  });
  const files = page.getByRole("list", { name: "Attached files" });
  // Slow enough to see it.
  const browser = await page.context().newCDPSession(page);
  const slow = (uploadThroughput: number) =>
    browser.send("Network.emulateNetworkConditions", {
      offline: false,
      latency: 0,
      downloadThroughput: -1,
      uploadThroughput,
    });
  await slow(200_000);
  await page
    .getByLabel("Attach files")
    .setInputFiles([file("slow.png", 4 << 20), file("next.png", 10)]);
  await expect(files).toContainText("Waits for the files before it");
  await expect(files).toContainText(/[1-9]\d?%/);
  await page.getByRole("button", { name: "Cancel slow.png" }).click();
  await slow(-1);
  await expect(files.getByRole("listitem")).toHaveCount(1);
  await expect(files).toContainText("+ ALT");
  await expect(files).toHaveText(/next\.png/);
  await server.fail("drive/files/create", {
    status: 400,
    code: "NO_FREE_SPACE",
  });
  await page
    .getByLabel("Attach files")
    .setInputFiles([file("full.png", 6 << 20)]);
  await expect(page.getByRole("main")).toContainText(
    "full.png was not uploaded. The drive of this account is full.",
  );
  await server.fail("drive/files/create");
  await page.getByRole("button", { name: "Remove full.png" }).click();
  await post(page, account).click();
  await expect(page.getByRole("main")).toContainText("Posted as");
  // Only the browser is slow here: the server may have the cancelled file
  // already, but no note has it.
  const next = (await server.written()).files.find(
    ({ by, name }) => by === account.username && name === "next.png",
  );
  expect(await postsBy(account)).toMatchObject([{ fileIds: [next?.id] }]);
});

test("reacting with one of thousands of emoji", async ({
  page,
  misskeys: [, server],
  problems,
}) => {
  await server.setEmojis(thousandsOfEmoji);
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "React to this",
  });
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto(`${account.base}/home`);
  const note = page
    .locator("[data-anchor]")
    .filter({ hasText: "React to this" });
  await note.getByRole("button", { name: "React", exact: true }).click();
  const picker = page.getByRole("dialog", { name: "Add a reaction" });
  const group = (name: string) =>
    picker.getByRole("button", { name: `${name} 150 emoji`, exact: true });
  await expect(group("Group 1")).toHaveAttribute("aria-expanded", "false");
  await expect(picker.getByRole("button", { name: /^:e/ })).toHaveCount(0);
  await group("Group 1").click();
  await expect(
    picker.getByRole("button", { name: ":e1:", exact: true }),
  ).toBeVisible();
  // Much less than there is, also at the end of the list.
  const list = picker.locator(".emoji-list");
  await list.evaluate((list) => list.scrollTo(0, list.scrollHeight));
  await expect(picker.getByRole("button", { name: /^Symbols/ })).toBeVisible();
  expect(await picker.getByRole("button").count()).toBeLessThan(150);
  await list.evaluate((list) => list.scrollTo(0, 0));
  await expect(group("Group 1")).toHaveAttribute("aria-expanded", "true");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    320,
  );
  await picker.getByLabel("Search").fill("alias4321");
  await picker.getByRole("button", { name: ":e4321:" }).click();
  const mine = note.locator(".reactions [aria-pressed=true]");
  await expect(mine).toContainText("1");
  await expect(mine.getByRole("img")).toHaveAttribute("alt", ":e4321:");
  await page.getByRole("button", { name: "Remove Reaction" }).click();
  await expect(mine).toHaveCount(0);
  await server.setEmojis({});
  expect(serious(problems)).toEqual([]);
});

test("renoting, taking it back, and deleting", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  const [id = ""] = await server.addNotes({
    by: "uma",
    text: "To pass on",
    onlyFor: account.username,
    more: { visibility: "public" },
  });
  await page.goto(`${account.base}/notes/${id}`);
  await page.getByRole("button", { name: "Renote" }).click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText(`Renote as ${account.address}?`);
  await dialog.getByRole("button", { name: "Renote" }).click();
  await expect(page.locator(".thread-note")).toContainText("1 renote");
  await page.getByRole("button", { name: "Take back the renote" }).click();
  await expect(page.locator(".thread-note")).not.toContainText("1 renote");

  await page.getByRole("button", { name: "Quote" }).click();
  await text(page).fill("A quote");
  await post(page, account).click();
  await page.getByRole("link", { name: "Show it" }).click();
  await expect(page.locator(".thread-note")).toContainText("A quote");
  await page.locator(".thread-note .more-menu summary").click();
  await page.getByRole("button", { name: "Delete" }).click();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect(page.locator(".thread-note")).toHaveText("It was deleted.");
  expect((await postsBy(account)).map(({ renoteId }) => renoteId)).toEqual([
    id,
    id,
  ]);
  expect(serious(problems)).toEqual([]);
});
test("the composer fits a small screen", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "To reply to",
  });
  await page.setViewportSize({ width: 320, height: 700 });
  const check = async () => {
    await page.getByLabel("Poll").check();
    await page.getByLabel("Content warning").first().check();
    await page.getByLabel("Attach files").setInputFiles([
      {
        name: `${"long".repeat(20)}.png`,
        mimeType: "image/png",
        buffer: Buffer.alloc(10),
      },
    ]);
    await describeFile(page, "long", "x");
    await page.getByRole("button", { name: "Emoji", exact: true }).click();
    await expect(page.getByRole("button", { name: /thumbs up/ })).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(320);
  };
  await page.goto(`${account.base}/compose`);
  await check();
  page.on("dialog", (dialog) => dialog.accept());
  await page.goto(`${account.base}/home`);
  const note = page.locator("[data-anchor]").filter({ hasText: "To reply to" });
  await note.getByRole("button", { name: "Reply" }).click();
  await check();
  expect(serious(problems)).toEqual([]);
});
