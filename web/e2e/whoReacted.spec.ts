import { expect, type Page } from "@playwright/test";

import { test } from "./test";
import { type Account, serious, start } from "./writing";

const popup = (page: Page) => page.locator(".who-reacted");

for (const [width, height] of [
  [360, 600],
  [1000, 800],
] as const) {
  test(`who reacted, at ${width} pixels`, async ({
    page,
    misskeys: [server],
    problems,
  }) => {
    const [account] = (await start(page, server)) as [Account];
    const names = Array.from({ length: 12 }, (_, i) => `r${i}`);
    await server.addNotes(
      ...["the first", "the second", "the third"].map((text) => ({
        by: "uma",
        onlyFor: account.username,
        text,
        reactions: { "👍": 14, "🎉": 1, "🇯🇵": 1, "🌷": 1 },
        reactedBy: [
          { by: "someone_with_a_very_long_name_indeed", reaction: "🌷" },
          ...names.map((by) => ({ by, reaction: "👍" })),
        ],
      })),
    );
    await page.setViewportSize({ width, height });
    await page.goto(`${account.base}/home`);
    const inside = async () => {
      await expect(popup(page)).toBeVisible();
      const box = await popup(page).boundingBox();
      expect(box?.x).toBeGreaterThanOrEqual(0);
      expect(box?.y).toBeGreaterThanOrEqual(0);
      expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(width);
      expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(height);
      return box;
    };
    for (const text of ["the first", "the third"]) {
      const note = page.locator("[data-anchor]").filter({ hasText: text });
      for (const name of ["👍 14", "🌷 1"]) {
        const reaction = note.getByRole("button", { name });
        await reaction.hover();
        // The one of the reaction before stays until then.
        await expect(popup(page)).toContainText(
          `React with ${name.split(" ")[0]}`,
        );
        await expect(popup(page).locator(".name").first()).toBeVisible();
        const box = await inside();
        const at = await reaction.boundingBox();
        // It does not lie over the reaction that one is about to click.
        const [top, bottom] = [box?.y ?? 0, (box?.y ?? 0) + (box?.height ?? 0)];
        const y = at?.y ?? 0;
        expect(bottom <= y || top >= y + 30, `${top}-${bottom} at ${y}`).toBe(
          true,
        );
      }
    }
    // Into the popup, and through it to the page.
    const note = page.locator("[data-anchor]").filter({ hasText: "the first" });
    await note.getByRole("button", { name: "👍 14" }).hover();
    await expect(popup(page).locator(".name")).toHaveCount(10);
    await expect(popup(page)).toContainText("React with 👍");
    await popup(page).getByRole("link", { name: "and 2 more" }).click();
    await expect(page.locator("h1")).toHaveText("Reactions");
    await expect(popup(page)).toHaveCount(0);
    await expect(page.locator(".user-item")).toHaveCount(12);
    await expect(page.locator(".kinds [aria-current]")).toHaveText("👍 14");
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);
    await page.locator(".kinds").getByRole("link", { name: "All 17" }).click();
    await expect(page.locator(".user-item")).toHaveCount(13);

    // One's own is there once it is given, and gone once it is not.
    await page.getByRole("button", { name: "🎉 1" }).click();
    await expect(page.locator(".user-item")).toHaveCount(14);
    await expect(page.locator(".user-item").first()).toContainText(
      `@${account.username}`,
    );
    await page.reload();
    await expect(page.locator(".user-item")).toHaveCount(14);
    await page.getByRole("button", { name: "Remove Reaction" }).click();
    await expect(page.locator(".user-item")).toHaveCount(13);
    expect(serious(problems)).toEqual([]);
  });
}

test("the keyboard opens the popup, and a dialog stays when it closes", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "look",
    reactions: { "👍": 1 },
    reactedBy: [{ by: "vic", reaction: "👍" }],
  });
  await page.goto(`${account.base}/home`);
  const note = page.locator("[data-anchor]").filter({ hasText: "look" });
  await note.getByRole("button", { name: "👍 1" }).focus();
  await page.keyboard.press("Shift+Tab");
  await page.keyboard.press("Tab");
  await expect(popup(page).locator(".name")).toHaveText(["The vic"]);
  await expect(note.getByRole("button", { name: "👍 1" })).toBeFocused();
  // On into the popup, which stays as long as the focus is in it.
  await page.keyboard.press("Tab");
  await expect(
    popup(page).getByRole("link", { name: "The vic" }),
  ).toBeFocused();
  await page.waitForTimeout(500);
  await expect(popup(page)).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(popup(page)).toHaveCount(0);
  await expect(note.getByRole("button", { name: "👍 1" })).toBeFocused();
  await page.waitForTimeout(500);
  await expect(popup(page)).toHaveCount(0);

  await note.getByRole("button", { name: "Reply" }).click();
  const reply = page.getByRole("dialog", { name: "Reply" });
  await reply.locator(".reactions li").hover();
  await expect(popup(page).locator(".name")).toHaveText(["The vic"]);
  const isOnTop = await popup(page).evaluate((box) => {
    const { x, y } = box.getBoundingClientRect();
    return box.contains(document.elementFromPoint(x + 20, y + 20));
  });
  expect(isOnTop).toBe(true);
  await page.keyboard.press("Escape");
  await expect(popup(page)).toHaveCount(0);
  await expect(reply).toBeVisible();
});

test("a finger adds a reaction and opens no popup", async ({
  page,
  browser,
  baseURL,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "touch me",
    reactions: { "👍": 1 },
    reactedBy: [{ by: "vic", reaction: "👍" }],
  });
  const context = await browser.newContext({
    baseURL: baseURL ?? "",
    storageState: await page.context().storageState(),
    hasTouch: true,
    isMobile: true,
    viewport: { width: 360, height: 700 },
  });
  const phone = await context.newPage();
  const asked: string[] = [];
  phone.on("request", (request) => {
    if (/\/reactions\?/.test(request.url())) asked.push(request.url());
  });
  await phone.goto(`${account.base}/home`);
  const note = phone.locator("[data-anchor]").filter({ hasText: "touch me" });
  await note.getByRole("button", { name: "👍 1" }).tap();
  await expect(note.getByRole("button", { name: "👍 2" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  // Longer than a pointer would have to rest.
  await phone.waitForTimeout(800);
  await expect(popup(phone)).toHaveCount(0);
  expect(asked).toEqual([]);
  await note.locator(".more-menu summary").tap();
  await note.getByRole("link", { name: "Who reacted to it" }).tap();
  await expect(phone.locator(".user-item")).toHaveCount(2);
  await context.close();
});
