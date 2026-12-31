import { expect } from "@playwright/test";

import { test } from "./test";
import { start } from "./writing";

test("pages take the whole width of the window", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = await start(page, server);
  for (const path of [`${account?.base}/home`, "/", "/settings/account"]) {
    await page.goto(path);
    for (const [width, left] of [
      [360, 0],
      [900, 96],
      [1200, 332],
      [2560, 332],
    ] as const) {
      await page.setViewportSize({ width, height: 800 });
      const box = await page.getByRole("main").boundingBox();
      // Hashtags stand beside the pages of accounts.
      const right = width >= 1400 && path.startsWith("/a/") ? 300 : 0;
      expect([path, box?.x, box?.width]).toEqual([
        path,
        left,
        width - left - right,
      ]);
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBe(width);
    }
  }
});

test("photos fit in wide notes", async ({ page, misskeys: [server] }) => {
  const [account] = await start(page, server);
  await server.forgetNotes();
  for (const length of [1, 2, 4]) {
    await server.addNotes({
      by: "uma",
      onlyFor: account?.username ?? "",
      text: `Photos: ${length}`,
      more: {
        files: Array.from({ length }, (_, i) => ({
          id: `${length}-${i}`,
          name: "photo.svg",
          type: "image/svg+xml",
          size: 1000,
          isSensitive: false,
          comment: null,
          url: `${server.url}/media/photo.svg`,
          thumbnailUrl: `${server.url}/media/photo.svg`,
          properties: { width: 2400, height: 1600 },
        })),
      },
    });
  }
  await page.goto(`${account?.base}/home`);
  for (const [width, columns] of [
    [360, 2],
    [1200, 2],
    [1700, 2],
    [1920, 4],
    [2560, 4],
  ] as const) {
    await page.setViewportSize({ width, height: 800 });
    const shapes = async (length: number) => {
      const images = page
        .locator(".note")
        .filter({ hasText: `Photos: ${length}` })
        .locator(".media img");
      await expect(images).toHaveCount(length);
      return images.evaluateAll((all) =>
        all.map((image) => {
          const { top, width, height } = image.getBoundingClientRect();
          return { top, shape: width / height };
        }),
      );
    };
    const [one] = await shapes(1);
    expect(one?.shape).toBeCloseTo(1.5, 1);
    for (const { shape } of await shapes(2))
      expect(shape).toBeCloseTo(4 / 3, 1);
    const four = await shapes(4);
    const first = four.filter(({ top }) => top === four[0]?.top);
    expect(first).toHaveLength(columns);
  }
});

test("popular hashtags show beside the page in a wide window", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = await start(page, server);
  await server.setHashtags(
    { tag: "caturday", usersCount: 12 },
    { tag: "\u732b", usersCount: 1 },
  );
  await server.calls();
  await page.setViewportSize({ width: 1399, height: 800 });
  await page.goto(`${account?.base}/home`);
  const tags = page.getByRole("complementary", { name: "Popular hashtags" });
  await expect(page.getByRole("main")).toBeVisible();
  await expect(tags).toBeHidden();
  expect(await server.calls()).not.toContain("hashtags/trend");

  await page.setViewportSize({ width: 1400, height: 800 });
  await expect(tags.getByRole("listitem")).toHaveText([
    "#caturday12 people",
    "#\u732b1 person",
  ]);
  await expect(tags.getByRole("link", { name: "#\u732b" })).toHaveAttribute(
    "href",
    `https://${server.host}/tags/%E7%8C%AB`,
  );
  // They stay with the next page of the account, and are not asked for again.
  await page.getByRole("link", { name: "Notifications" }).first().click();
  await page.waitForURL("**/notifications");
  await expect(tags.getByRole("listitem")).toHaveCount(2);
  expect(
    (await server.calls()).filter((call) => call === "hashtags/trend"),
  ).toHaveLength(1);
  await page.goto("/settings/account");
  await expect(tags).toHaveCount(0);
});
