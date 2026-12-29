import { expect, type Page } from "@playwright/test";

import { test } from "./test";

const theme = (page: Page, name: string) => page.getByRole("radio", { name });

async function expectInteractive(page: Page) {
  const html = page.locator("html");
  // Until the script has run, a choice has no effect.
  await expect(async () => {
    if (!(await theme(page, "Dark").isVisible())) {
      await page.getByRole("button", { name: "Theme" }).click();
    }
    await theme(page, "System").check({ timeout: 1000 });
    await theme(page, "Dark").check({ timeout: 1000 });
    await expect(html).toHaveAttribute("data-theme", "dark", { timeout: 200 });
  }).toPass();
}

test("the front page", async ({ page, request, problems, rendered }) => {
  // On a busy host the first answer may miss the time limit.
  await expect(async () => {
    const html = await (await request.get("/")).text();
    expect(html.includes("<h1>")).toBe(rendered);
    expect(html).toContain('rel="canonical" href="https://mikao.example/"');
  }).toPass({ timeout: 10_000 });

  const response = await page.goto("/");
  expect(response?.status()).toBe(200);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page).toHaveTitle(/^mikao - /);
  await expect(page.locator("meta[name=description]")).toHaveCount(1);
  await expectInteractive(page);

  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
  await page.getByRole("button", { name: "Theme" }).click();
  await expect(theme(page, "Dark")).toBeChecked();
  await expectInteractive(page);
  expect(problems).toEqual([]);
});

test("a missing page and the way home", async ({ page, problems }) => {
  const response = await page.goto("/missing");
  expect(response?.status()).toBe(404);
  await expect(page).toHaveTitle(/^Page not found/);
  await expectInteractive(page);

  await page.evaluate(() => Object.assign(window, { stayed: true }));
  await page.getByRole("link", { name: "front page" }).click();
  await expect(page).toHaveTitle(/^mikao - /);
  expect(new URL(page.url()).pathname).toBe("/");
  expect(await page.evaluate(() => "stayed" in window)).toBe(true);

  await page.goBack();
  await expect(page).toHaveTitle(/^Page not found/);
  // Chromium reports the status of the document and of its view.
  expect(problems.filter((text) => !text.includes("404"))).toEqual([]);
});

test("going back loads the document if the view is missing", async ({
  page,
}) => {
  await page.goto("/missing#fragment");
  await expectInteractive(page);
  await page.getByRole("link", { name: "front page" }).click();
  await expect(page).toHaveTitle(/^mikao - /);

  await page.route("**/api/v1/pages/**", (route) => route.abort());
  await page.evaluate(() => history.back());
  await expect(page.locator("h1")).toHaveText("Page not found");
  expect(new URL(page.url()).hash).toBe("#fragment");
});

test("the front page is readable without scripts", async ({
  browser,
  baseURL,
  rendered,
}) => {
  test.skip(!rendered);
  const context = await browser.newContext({ javaScriptEnabled: false });
  const page = await context.newPage();
  await expect(async () => {
    await page.goto(baseURL ?? "");
    await expect(page.locator("h1")).toBeVisible({ timeout: 200 });
  }).toPass({ timeout: 10_000 });
  await context.close();
});
