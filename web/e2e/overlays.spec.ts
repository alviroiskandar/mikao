import { expect, type Page } from "@playwright/test";

import { test } from "./test";
import { type Account, start } from "./writing";

// What lies over the page: replies and quotes.

const note = (page: Page, text: string) =>
  page.locator("[data-anchor]").filter({ hasText: text });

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
