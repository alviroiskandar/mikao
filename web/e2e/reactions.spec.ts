import { expect, type Page } from "@playwright/test";

import { test } from "./test";
import { type Account, serious, start, thousandsOfEmoji } from "./writing";

const reaction = (page: Page, name: string) =>
  page.locator(".thread-note .reactions").getByRole("button", { name });

test("a click on a reaction adds, replaces and removes", async ({
  page,
  misskeys: [, server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.setEmojis(thousandsOfEmoji);
  const [id = ""] = await server.addNotes({
    by: "uma",
    onlyFor: account.username,
    text: "What do you think?",
    reactions: { "\u2764": 3, "👍": 2, ":e7@.:": 1, ":dog@b.example:": 1 },
  });
  await page.setViewportSize({ width: 360, height: 700 });
  await page.goto(`${account.base}/notes/${id}`);
  await reaction(page, "👍").click();
  await expect(reaction(page, "👍 3")).toHaveAttribute("aria-pressed", "true");
  // With the keyboard alone.
  await reaction(page, ":e7:").press("Enter");
  await expect(reaction(page, ":e7: 2")).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(reaction(page, "👍 2")).toHaveAttribute("aria-pressed", "false");
  await expect(reaction(page, ":dog:")).toHaveCount(0);

  // It is there after a reload, and among the recent ones.
  await page.reload();
  await expect(reaction(page, ":e7: 2")).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await page.getByRole("button", { name: "React", exact: true }).click();
  const picker = page.getByRole("dialog", { name: "Add a reaction" });
  await expect(picker.getByRole("heading").nth(1)).toHaveText("Recently used");
  const recent = picker.locator(".emoji-row").first().getByRole("button");
  await expect(recent).toHaveCount(2);
  await expect(recent.first()).toHaveAttribute("aria-label", ":e7:");
  await page.keyboard.press("Escape");

  await reaction(page, ":e7:").click();
  await expect(reaction(page, ":e7: 1")).toHaveAttribute(
    "aria-pressed",
    "false",
  );
  await server.setEmojis({});
  expect(serious(problems)).toEqual([]);
});

test("a finger that scrolls does not react", async ({
  browser,
  page,
  misskeys: [server],
  baseURL,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes(
    ...Array.from({ length: 10 }, (_, i) => ({
      by: "uma",
      onlyFor: account.username,
      text: `Note ${i}`,
      reactions: { "👍": 2 },
    })),
  );
  const context = await browser.newContext({
    baseURL: baseURL ?? "",
    storageState: await page.context().storageState(),
    hasTouch: true,
    isMobile: true,
    viewport: { width: 360, height: 700 },
  });
  const phone = await context.newPage();
  const sent: string[] = [];
  phone.on("request", (request) => {
    if (request.method() !== "GET") sent.push(request.url());
  });
  await phone.goto(`${account.base}/home`);
  const thumb = phone.getByRole("button", { name: "👍 2" }).nth(3);
  await expect(thumb).toBeEnabled();
  await thumb.scrollIntoViewIfNeeded();
  const box = await thumb.boundingBox();
  const [x, y] = [(box?.x ?? 0) + 15, (box?.y ?? 0) + 15];
  const devtools = await context.newCDPSession(phone);
  const before = await phone.evaluate(() => scrollY);
  const touch = (type: "touchStart" | "touchMove" | "touchEnd", to: number) =>
    devtools.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: type === "touchEnd" ? [] : [{ x, y: to }],
    });
  await touch("touchStart", y);
  for (let moved = 10; moved <= 150; moved += 10) {
    await touch("touchMove", y + moved);
  }
  // The page glides on when the finger is gone, and a tap would only stop it.
  const glide = await phone.evaluateHandle(() => ({
    ended: new Promise<void>((done) => {
      document.addEventListener("scrollend", () => done(), { once: true });
    }),
  }));
  await touch("touchEnd", 0);
  await glide.evaluate(({ ended }) => ended);
  await expect
    .poll(() => phone.evaluate(() => scrollY))
    .toBeLessThan(before - 50);
  expect(sent).toEqual([]);
  // A tap does.
  await thumb.tap();
  await expect.poll(() => sent.length).toBe(1);
  await context.close();
});
