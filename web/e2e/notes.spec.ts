import { expect, type Page } from "@playwright/test";

import { startSamples } from "./servers";
import { test as base } from "./test";

/** Opens the samples of notes, which need neither Go nor the renderer. */
const test = base.extend<{ samples: string }, { samplesServer: string }>({
  samplesServer: [
    // biome-ignore lint/correctness/noEmptyPattern: Playwright demands it
    async ({}, use) => {
      const server = await startSamples();
      await use(`http://127.0.0.1:${server.port}/`);
      await server.stop();
    },
    { scope: "worker" },
  ],
  samples: async ({ samplesServer, rendered }, use) => {
    test.skip(!rendered, "It would be the same test again.");
    await use(samplesServer);
  },
});

const sample = (page: Page, title: string) =>
  page.getByRole("region", { name: title, exact: true });

test("the samples have mikao's policy", async ({ request, samples }) => {
  const policyOf = async (url: string) =>
    // Without the servers for development, which only mikao has.
    (await request.get(url))
      .headers()
      ["content-security-policy"]?.replace(/ http:\/\/[^ ;]+/g, "");
  expect(await policyOf(samples)).toBe(await policyOf("/"));
});

test("notes look the same in both renderings, and are styled", async ({
  page,
  samples,
  problems,
}) => {
  await page.goto(samples);
  // The server cannot send this colour; it proves that React runs, and
  // that the policy lets it set styles.
  const green = sample(page, "Still effects").getByText("green");
  await expect(green).toHaveCSS("color", "rgb(0, 136, 0)");
  await expect(sample(page, "Inline markup")).toContainText(":broken:");
  // The emoji and the image that are missing on purpose.
  expect(problems.filter((text) => !text.includes("404"))).toEqual([]);
});

for (const width of [320, 1000]) {
  test(`notes stay in their place at ${width} pixels`, async ({
    page,
    samples,
  }) => {
    await page.setViewportSize({ width, height: 800 });
    await page.goto(samples);
    await expect(sample(page, "Still effects").getByText("green")).toHaveCSS(
      "color",
      "rgb(0, 136, 0)",
    );
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth),
    ).toBe(width);

    // Whatever their markup does, all that is not markup stays on top.
    const covered = await page.evaluate(() => {
      const found: string[] = [];
      const visible = "h2, .name, .marker, .note-header time, footer button";
      for (const element of document.querySelectorAll(visible)) {
        element.scrollIntoView({ block: "center" });
        const { x, y, width, height } = element.getBoundingClientRect();
        const top = document.elementFromPoint(x + width / 2, y + height / 2);
        if (!element.contains(top) && !top?.contains(element)) {
          found.push(`${element.textContent} by ${top?.outerHTML}`);
        }
      }
      return found;
    });
    expect(covered).toEqual([]);

    // Every link with a label shows its host.
    const hosts = sample(page, "Hostile links").locator("a .mfm-host");
    expect(await hosts.count()).toBeGreaterThan(3);
    for (const host of await hosts.all()) {
      await host.scrollIntoViewIfNeeded();
      const seen = await host.evaluate((element) => {
        const text = element.closest(".mfm")?.getBoundingClientRect();
        return [...element.getClientRects()].every((box) => {
          const [x, y] = [box.x + box.width / 2, box.y + box.height / 2];
          const inside =
            text !== undefined &&
            box.left >= text.left - 1 &&
            box.right <= text.right + 1;
          return inside && element.contains(document.elementFromPoint(x, y));
        });
      });
      expect(seen).toBe(true);
    }
  });
}

test("hidden media loads only when it is shown", async ({ page, samples }) => {
  const requested: string[] = [];
  page.on("request", (request) => requested.push(request.url()));
  await page.route("https://media.example/**", (route) => route.abort());
  await page.goto(samples);
  const warned = sample(page, "Content warning");
  const button = warned.getByRole("button", { name: "Show content" });
  await expect(warned.getByRole("img", { name: "Image" })).toHaveCount(0);

  // With the keyboard alone, and again until React listens.
  await expect(async () => {
    // Its name is another one once it has worked, also if that took longer.
    if (await button.isVisible()) await button.press("Enter", { timeout: 500 });
    await expect(warned.getByText("Cake!")).toBeVisible({ timeout: 200 });
  }).toPass();
  await expect(warned.getByRole("img", { name: "Image" })).toBeVisible();
  await expect(
    warned.getByRole("button", { name: "Hide content" }),
  ).toHaveAttribute("aria-expanded", "true");
  // Neither video nor audio loads by itself.
  expect(requested.filter((url) => url.includes("media.example"))).toEqual([]);
});

test("without the script, a photo is a link to the original", async ({
  browser,
  samples,
}) => {
  const context = await browser.newContext({ javaScriptEnabled: false });
  const page = await context.newPage();
  await page.goto(samples);
  const [tab] = await Promise.all([
    context.waitForEvent("page"),
    sample(page, "One image")
      .getByRole("link", { name: "A sun over two hills" })
      .click(),
  ]);
  await expect(tab).toHaveURL(/\/media\/photo\.svg$/);
  await context.close();
});

test("images keep their place before they load", async ({ page, samples }) => {
  await page.route("**/photo.svg", () => {});
  await page.goto(samples, { waitUntil: "commit" });
  const image = sample(page, "One image").getByRole("img", {
    name: "A sun over two hills",
  });
  const box = await image.boundingBox();
  expect((box?.width ?? 0) / (box?.height ?? 1)).toBeCloseTo(1.5, 1);
});

test("the original shows if the preview of an image is broken", async ({
  page,
  samples,
}) => {
  await page.goto(samples);
  const image = sample(page, "An image whose preview is broken").getByRole(
    "img",
    { name: "Hills again" },
  );
  await image.scrollIntoViewIfNeeded();
  await expect
    .poll(() => image.evaluate((one: HTMLImageElement) => one.naturalWidth))
    .toBeGreaterThan(0);
});

for (const reducedMotion of ["reduce", "no-preference"] as const) {
  test(`effects with reduced motion: ${reducedMotion}`, async ({
    page,
    samples,
  }) => {
    await page.emulateMedia({ reducedMotion });
    await page.goto(samples);
    const animations = await page.evaluate(
      () => document.getAnimations().length,
    );
    if (reducedMotion === "reduce") expect(animations).toBe(0);
    else expect(animations).toBeGreaterThan(10);
  });
}

test("emoji are pictures of mikao's own, and digits stay digits", async ({
  page,
  samples,
}) => {
  await page.goto(samples);
  await page.evaluate(() => document.fonts.ready);
  const devtools = await page.context().newCDPSession(page);
  await devtools.send("DOM.enable");
  await devtools.send("CSS.enable");
  const { root } = await devtools.send("DOM.getDocument");
  /** How many signs of an element come from which font. */
  const fontsOf = async (selector: string) => {
    const { nodeId } = await devtools.send("DOM.querySelector", {
      nodeId: root.nodeId,
      selector,
    });
    const { fonts } = await devtools.send("CSS.getPlatformFontsForNode", {
      nodeId,
    });
    return fonts.filter(({ familyName }) => familyName.includes("Twemoji"));
  };
  const text = sample(page, "Emoji").locator(".mfm");
  await text.evaluate((element) => element.setAttribute("id", "text"));
  // Five emoji, each a single picture, and nothing else.
  expect(await fontsOf("#text")).toMatchObject([{ glyphCount: 5 }]);
  for (const sign of ["\u2764", "1️⃣"]) {
    const reaction = page.locator(".reaction").getByText(sign, { exact: true });
    await reaction.evaluate((element) => element.setAttribute("id", "sign"));
    expect(await fontsOf("#sign")).toMatchObject([{ glyphCount: 1 }]);
    await reaction.evaluate((element) => element.removeAttribute("id"));
  }
});

test("a page without emoji does not load their pictures", async ({ page }) => {
  const fonts: string[] = [];
  page.on("request", (request) => {
    if (request.resourceType() === "font") fonts.push(request.url());
  });
  await page.goto("/login");
  await expect(page.getByLabel("Password")).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  expect(fonts).toEqual([]);
});
