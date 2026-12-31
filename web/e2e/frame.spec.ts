import { expect } from "@playwright/test";

import { test } from "./test";
import { start } from "./writing";

test("pages take the whole width of the window", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = await start(page, server);
  for (const path of [`${account?.base}/`, "/", "/settings/account"]) {
    await page.goto(path);
    for (const [width, left] of [
      [360, 0],
      [900, 96],
      [1200, 332],
      [2560, 332],
    ] as const) {
      await page.setViewportSize({ width, height: 800 });
      const box = await page.getByRole("main").boundingBox();
      expect([path, box?.x, box?.width]).toEqual([path, left, width - left]);
      expect(
        await page.evaluate(() => document.documentElement.scrollWidth),
      ).toBe(width);
    }
  }
});
