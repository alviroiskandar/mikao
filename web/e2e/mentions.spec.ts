import { expect, type Page } from "@playwright/test";

import { test } from "./test";
import { type Account, postsBy, serious, start, text } from "./writing";

const note = (page: Page, text: string) =>
  page.locator("[data-anchor]").filter({ hasText: text });

for (const [width, height] of [
  [360, 420], // About what a keyboard leaves.
  [1000, 800],
] as const) {
  test(`suggestions in a reply at ${width} pixels`, async ({
    page,
    misskeys: [server],
    problems,
  }) => {
    const [account] = (await start(page, server)) as [Account];
    await server.addUsers(
      ...["anna", "annabel", "annika"].map((username) => ({ username })),
    );
    await server.addNotes({
      by: "uma",
      onlyFor: account.username,
      text: "Who comes?",
    });
    await page.setViewportSize({ width, height });
    await page.goto(`${account.base}/home`);
    await note(page, "Who comes?")
      .getByRole("button", { name: "Reply" })
      .click();
    await expect(text(page)).toBeFocused();
    await text(page).press("End");
    await text(page).pressSequentially("Perhaps @ann");
    const list = page.getByRole("listbox", { name: "Users" });
    await expect(list.getByRole("option")).toHaveCount(3);
    const box = await list.boundingBox();
    expect(box?.x).toBeGreaterThanOrEqual(0);
    expect(box?.y).toBeGreaterThanOrEqual(0);
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(width);
    expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(height);
    // Nothing covers it, not even the dialog that it belongs to.
    const isOnTop = await list
      .getByRole("option")
      .first()
      .evaluate((option) => {
        const { x, y } = option.getBoundingClientRect();
        return option.contains(document.elementFromPoint(x + 30, y + 10));
      });
    expect(isOnTop).toBe(true);

    // The key closes the list, and the reply stays.
    await page.keyboard.press("Escape");
    await expect(list).toHaveCount(0);
    await expect(text(page)).toBeFocused();
    await text(page).pressSequentially(" or @annik");
    await expect(list.getByRole("option")).toHaveCount(1);
    await page.keyboard.press("Tab");
    await expect(text(page)).toHaveValue(/Perhaps @ann or @annika $/);
    await expect(text(page)).toBeFocused();
    await text(page).pressSequentially("and @anna");
    await list.getByRole("option").nth(1).click();
    await expect(text(page)).toHaveValue(/and @annabel $/);
    await expect(text(page)).toBeFocused();
    expect(serious(problems)).toEqual([]);
  });
}

test("a mention has the photo of the user, also where the text breaks", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  const asked: string[] = [];
  await page.route("https://**/avatar/**", (route) => {
    asked.push(decodeURIComponent(new URL(route.request().url()).pathname));
    return asked.length === 1
      ? route.fulfill({
          contentType: "image/svg+xml",
          body: '<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"/>',
        })
      : route.abort();
  });
  const long = `somebody_${"with_a_long_name_".repeat(5)}`;
  await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: `Hi @${account.username} and @${long}@far.example and all`,
  });
  await page.setViewportSize({ width: 360, height: 700 });
  await page.goto(`${account.base}/home`);
  const at = note(page, "and all");
  await expect(at.locator(".mention")).toHaveCount(2);
  await expect(at.locator(".mention.self")).toHaveText(`@${account.username}`);
  await expect.poll(() => asked.length).toBe(2);
  expect(asked).toContain(`/avatar/@${long}@far.example`);
  // The one that is missing takes the same room.
  const photos = at.locator(".mention-photo");
  await expect(at.locator("img.mention-photo")).toHaveCount(1);
  const [first, second] = [
    await photos.nth(0).boundingBox(),
    await photos.nth(1).boundingBox(),
  ];
  expect(second?.width).toBe(first?.width);
  expect(second?.height).toBe(first?.height);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    360,
  );
});

test("a reply begins with the names, and is no draft with these alone", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    by: "uma",
    text: `Hello @${account.username} and @eve@far.example, who comes?`,
    onlyFor: account.username,
    more: { visibility: "public" },
  });
  await page.goto(`${account.base}/home`);
  const at = note(page, "who comes?");
  const button = at.getByRole("button", { name: "Reply" });
  await button.click();
  await expect(text(page)).toHaveValue("@uma @eve@far.example ");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(at).not.toContainText("draft");

  // One goes on writing after them.
  await button.click();
  await expect(text(page)).toBeFocused();
  await page.keyboard.type("I do");
  await page.keyboard.press("Escape");
  await expect(at).toContainText("Your reply is kept as a draft.");
  await page.reload();
  await button.click();
  await expect(text(page)).toHaveValue("@uma @eve@far.example I do");
  await page.keyboard.type(".");
  await page.getByRole("button", { name: /^Post as/ }).click();
  await expect(at).toContainText("Posted as");
  expect(await postsBy(account)).toMatchObject([
    { text: "@uma @eve@far.example I do.", visibility: "public" },
  ]);
  expect(serious(problems)).toEqual([]);
});
