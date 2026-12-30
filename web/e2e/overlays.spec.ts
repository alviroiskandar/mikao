import { expect, type Locator, type Page } from "@playwright/test";

import { test } from "./test";
import { type Account, postsBy, serious, start, text } from "./writing";

// What lies over the page: the picker for emoji, replies and quotes.

const note = (page: Page, text: string) =>
  page.locator("[data-anchor]").filter({ hasText: text });

const active = (page: Page) =>
  page.evaluate(() => document.activeElement?.textContent);

test("a reply lies over the page, and the picker over the reply", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes(
    { by: "uma", onlyFor: account.username, text: "The one above" },
    { by: "uma", onlyFor: account.username, text: "To be answered" },
  );
  await page.setViewportSize({ width: 1000, height: 800 });
  await page.goto(`${account.base}/home`);
  const answered = note(page, "To be answered");
  const before = await answered.boundingBox();
  const button = answered.getByRole("button", { name: "Reply" });
  await button.click();
  const reply = page.getByRole("dialog", { name: "Reply" });
  await expect(text(page)).toBeFocused();
  await expect(reply.locator(".answered")).toContainText("To be answered");
  const middle = await reply.evaluate((dialog) => {
    const { left, right } = dialog.getBoundingClientRect();
    return (left + right) / 2;
  });
  expect(middle).toBeCloseTo(500, -1);
  // Nothing below it has moved.
  expect(await answered.boundingBox()).toEqual(before);
  await text(page).fill("Hello world");

  // An emoji goes where the text was edited last.
  await text(page).press("Home");
  await reply.getByRole("button", { name: "Emoji", exact: true }).click();
  const picker = page.getByRole("dialog", { name: "Emoji for the text" });
  await expect(picker.getByLabel("Search")).toBeFocused();
  await picker.getByRole("button", { name: /thumbs up/ }).click();
  await picker.getByLabel("Search").fill("party");
  await picker.getByLabel("Search").press("Enter");
  await expect(text(page)).toHaveValue("👍🥳Hello world");
  await expect(picker).toContainText("Added 👍 🥳");

  // Browsers empty the field first. Then only what is on top closes.
  await page.keyboard.press("Escape");
  await expect(picker.getByLabel("Search")).toHaveValue("");
  await page.keyboard.press("Escape");
  await expect(picker).toHaveCount(0);
  await expect(reply).toBeVisible();
  await expect(text(page)).toBeFocused();

  // Who does not choose a file, or selects a text to its end and beyond,
  // does not mean to close the reply.
  await page
    .getByLabel("Attach files")
    .evaluate((input) =>
      input.dispatchEvent(new Event("cancel", { bubbles: true })),
    );
  const box = await text(page).boundingBox();
  await page.mouse.move((box?.x ?? 0) + 20, (box?.y ?? 0) + 10);
  await page.mouse.down();
  await page.mouse.move(5, 5);
  await page.mouse.up();
  await expect(reply).toBeVisible();

  await page.mouse.click(5, 5);
  await expect(reply).toHaveCount(0);
  await expect(answered).toContainText("Your reply is kept as a draft.");
  expect(await active(page)).toBe("Reply");
  await button.press("Enter");
  await expect(text(page)).toHaveValue("👍🥳Hello world");
  await reply.getByRole("button", { name: /^Post as/ }).click();
  await expect(answered).toContainText("Posted as");
  await expect(reply).toHaveCount(0);
  expect(await postsBy(account)).toMatchObject([
    { text: "👍🥳Hello world", visibility: "specified" },
  ]);
  expect(serious(problems)).toEqual([]);
});

test("a reply does not close while a file is on its way", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "Show me",
  });
  await page.route("**/files*", () => {}); // It never arrives.
  await page.goto(`${account.base}/home`);
  await note(page, "Show me").getByRole("button", { name: "Reply" }).click();
  await page.getByLabel("Attach files").setInputFiles({
    name: "sun.png",
    mimeType: "image/png",
    buffer: Buffer.from("a"),
  });
  await expect(page.getByRole("progressbar")).toBeVisible();
  const questions: string[] = [];
  let answer = false;
  page.on("dialog", async (dialog) => {
    questions.push(dialog.message());
    await (answer ? dialog.accept() : dialog.dismiss());
  });
  const reply = page.getByRole("dialog", { name: "Reply" });
  await page.keyboard.press("Escape");
  await expect.poll(() => questions.length).toBe(1);
  await page.keyboard.press("Escape");
  await expect.poll(() => questions.length).toBe(2);
  await expect(reply).toBeVisible();
  answer = true;
  await reply.getByRole("button", { name: "Close" }).first().click();
  await expect(reply).toHaveCount(0);
  expect(questions[2]).toContain("A file is still on its way.");
});

test("the fields of a reply begin at the left, as on a page", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "To be answered",
  });
  await page.setViewportSize({ width: 1000, height: 800 });
  await page.goto(`${account.base}/home`);
  const answered = note(page, "To be answered");
  await answered.getByRole("button", { name: "Reply" }).click();
  const reply = page.getByRole("dialog", { name: "Reply" });
  const left = async (locator: Locator) =>
    (await locator.boundingBox())?.x ?? Number.NaN;
  const visibility = reply.getByLabel("Who can see it");
  await visibility.selectOption("specified");
  expect(
    Math.abs(
      (await left(reply.getByLabel("Add a user"))) - (await left(text(page))),
    ),
  ).toBeLessThan(2);
});

for (const [width, height] of [
  [360, 700],
  [360, 380], // A keyboard leaves about that much.
  [1000, 800],
] as const) {
  test(`overlays stay on a screen of ${width} by ${height}`, async ({
    page,
    misskeys: [server],
    problems,
  }) => {
    const [account] = (await start(page, server)) as [Account];
    await server.addNotes(
      ...Array.from({ length: 6 }, (_, i) => ({
        by: "uma",
        onlyFor: account.username,
        text: `Note ${i} ${"with a long text ".repeat(30)}`,
      })),
    );
    await page.setViewportSize({ width, height });
    await page.goto(`${account.base}/home`);
    const inside = async (name: string) => {
      const dialog = page.getByRole("dialog", { name });
      await expect(dialog).toBeVisible();
      const box = await dialog.boundingBox();
      expect(box?.x).toBeGreaterThanOrEqual(0);
      expect(box?.y).toBeGreaterThanOrEqual(0);
      expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(width);
      expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(height);
      return dialog;
    };
    for (const i of [5, 3, 0]) {
      const at = note(page, `Note ${i} `);
      await at.getByRole("button", { name: "React" }).click();
      const picker = await inside("Add a reaction");
      await expect(picker.getByLabel("Search")).toBeInViewport({ ratio: 1 });
      await expect(
        picker.getByRole("button", { name: /thumbs up/ }),
      ).toBeInViewport({ ratio: 1 });
      await page.keyboard.press("Escape");
    }
    const at = note(page, "Note 3 ");
    await at.getByRole("button", { name: "Reply" }).click();
    await inside("Reply");
    await expect(text(page)).toBeFocused();
    await expect(text(page)).toBeInViewport({ ratio: 0.3 });
    await expect(page.locator(".answered")).toBeInViewport({ ratio: 0.3 });
    expect(serious(problems)).toEqual([]);
  });
}
