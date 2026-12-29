import { expect, type Page } from "@playwright/test";

import type { Misskey } from "./servers";
import { test } from "./test";
import { serious, start } from "./writing";

interface File {
  id: string;
  type?: string;
  sensitive?: boolean;
  comment?: string;
  /** Without one, it is the photo or the film of the server. */
  url?: string;
  thumbnailUrl?: string | null;
  properties?: { width?: number; height?: number };
}

/** Files as Misskey tells of them. Their names are in their URLs. */
const filesOf = (server: Misskey, files: File[]) =>
  files.map(({ id, type = "image/svg+xml", sensitive = false, ...more }) => {
    const media = `${server.url}/media`;
    const film = type.startsWith("video/");
    return {
      id,
      name: id,
      type,
      size: 1000,
      isSensitive: sensitive,
      comment: `About ${id}`,
      url: `${media}/${film ? "film.webm" : "photo.svg"}?${id}`,
      thumbnailUrl: `${media}/photo.svg?${id}-small`,
      properties: film
        ? { width: 640, height: 360 }
        : { width: 2400, height: 1600 },
      ...more,
    };
  });

/** Opens the home timeline with a note that has the files. */
async function open(page: Page, server: Misskey, files: File[], more = 0) {
  const [account] = await start(page, server);
  if (account === undefined) throw new Error("no account");
  await server.forgetNotes();
  const add = (text: string, given: File[] = []) =>
    server.addNotes({
      by: "uma",
      onlyFor: account.username,
      text,
      more: { files: filesOf(server, given) },
    });
  for (let i = 0; i < more; i++) await add(`Before ${i}`);
  await add("With files", files);
  for (let i = 0; i < more; i++) await add(`After ${i}`);
  await page.goto(`${account.base}/home`);
  // Links open the viewer once the script runs.
  if (files.some(({ sensitive }) => !sensitive)) {
    await expect(page.locator(".media [aria-haspopup]").first()).toBeAttached();
  }
  return { account, add };
}

const photo = (page: Page, id: string) =>
  page.getByRole("main").getByRole("link", { name: `About ${id}` });
const viewer = (page: Page) =>
  page.getByRole("dialog", { name: "Images and videos of the note" });
const place = (page: Page) => page.locator(".viewer-place");
const shown = (page: Page) => page.locator(".viewer-slide:not([inert])");
/** Waits until nothing slides any more. */
const settled = (page: Page) =>
  expect
    .poll(() =>
      page.evaluate(() =>
        document
          .querySelector("dialog")
          ?.getAnimations({ subtree: true })
          .every(({ playState }) => playState === "finished"),
      ),
    )
    .toBe(true);

test("photos open over the page and go on by keys and buttons", async ({
  page,
  context,
  misskeys: [server],
  problems,
}) => {
  await open(page, server, [{ id: "a" }, { id: "b" }, { id: "c" }], 8);
  const url = page.url();
  await photo(page, "b").scrollIntoViewIfNeeded();
  const box = await photo(page, "b").boundingBox();
  expect(await page.evaluate(() => scrollY)).toBeGreaterThan(0);

  // Ctrl opens a tab, as it does on links.
  const [tab] = await Promise.all([
    context.waitForEvent("page"),
    photo(page, "b").click({ modifiers: ["ControlOrMeta"] }),
  ]);
  await tab.close();
  await expect(viewer(page)).toHaveCount(0);

  await photo(page, "b").click();
  await expect(viewer(page)).toBeVisible();
  await expect(viewer(page)).toBeFocused();
  await expect(place(page)).toHaveText("2 of 3");
  await expect(viewer(page).getByRole("status").first()).toHaveText(
    "Image 2 of 3. About b",
  );
  const picture = shown(page).getByRole("img", { name: "About b" });
  await expect(picture).toBeVisible();
  // All of it is on the screen.
  const seen = await picture.boundingBox();
  const { width, height } = page.viewportSize() ?? { width: 0, height: 0 };
  expect(seen?.x).toBeGreaterThanOrEqual(0);
  expect((seen?.x ?? 0) + (seen?.width ?? 0)).toBeLessThanOrEqual(width);
  expect((seen?.y ?? 0) + (seen?.height ?? 0)).toBeLessThanOrEqual(height);
  expect((seen?.width ?? 0) / (seen?.height ?? 1)).toBeCloseTo(1.5, 1);

  await page.keyboard.press("ArrowRight");
  await expect(place(page)).toHaveText("3 of 3");
  await page.keyboard.press("ArrowRight");
  await expect(place(page)).toHaveText("3 of 3");
  await page.keyboard.press("Home");
  await expect(place(page)).toHaveText("1 of 3");
  await page.keyboard.press("End");
  await expect(place(page)).toHaveText("3 of 3");
  await viewer(page).getByRole("button", { name: "Previous" }).click();
  await expect(place(page)).toHaveText("2 of 3");
  await viewer(page).getByRole("button", { name: "Next" }).click();
  await expect(place(page)).toHaveText("3 of 3");
  const original = viewer(page).getByRole("link", { name: "original" });
  await expect(original).toHaveAttribute("href", /photo\.svg\?c$/);
  await expect(original).toHaveAttribute("referrerpolicy", "no-referrer");

  // The page does not scroll behind it.
  await page.mouse.wheel(0, 500);
  await page.keyboard.press("PageDown");
  await page.keyboard.press("Space");
  await page.keyboard.press("Escape");
  await expect(viewer(page)).toHaveCount(0);
  // Not by the scroll position: what appears above the notes changes it.
  const after = await photo(page, "b").boundingBox();
  expect(Math.abs((after?.y ?? 0) - (box?.y ?? 0))).toBeLessThan(3);
  await expect(photo(page, "b")).toBeFocused();
  expect(page.url()).toBe(url);

  // So do the button and a click beside the photo.
  await page.keyboard.press("Enter");
  await viewer(page).getByRole("button", { name: "Close" }).click();
  await expect(viewer(page)).toHaveCount(0);
  await photo(page, "a").click();
  await expect(shown(page).getByRole("img", { name: "About a" })).toBeVisible();
  await page.waitForTimeout(450);
  await shown(page).getByRole("img", { name: "About a" }).click();
  await expect(viewer(page)).toBeVisible();
  await page.mouse.click(100, height / 4);
  await expect(viewer(page)).toHaveCount(0);
  expect(serious(problems)).toEqual([]);
});

test("going back closes the viewer and stays on the page", async ({
  page,
  misskeys: [server],
}) => {
  const { account, add } = await open(page, server, [{ id: "a" }], 12);
  const loads: string[] = [];
  page.on("request", (request) => {
    if (request.url().includes("/api/v1/pages/")) loads.push(request.url());
  });
  const top = () =>
    photo(page, "a").evaluate((element) =>
      Math.round(element.getBoundingClientRect().top),
    );
  await photo(page, "a").scrollIntoViewIfNeeded();
  const length = await page.evaluate(() => history.length);
  const before = await top();
  await photo(page, "a").click();
  await expect(viewer(page)).toBeVisible();
  // The page grows above, and what one reads stays all the same.
  await add("While it is open");
  await page
    .getByRole("link", { name: "Show newer notes", includeHidden: true })
    .evaluate((link: HTMLElement) => link.click());
  await expect(page.locator(".notes > li")).toHaveCount(26);
  const meanwhile = await page.evaluate(() => scrollY);
  await page.goBack();
  await expect(viewer(page)).toHaveCount(0);
  await expect(photo(page, "a")).toBeFocused();
  expect(await page.evaluate(() => scrollY)).toBe(meanwhile);
  expect(Math.abs((await top()) - before)).toBeLessThan(3);
  expect(page.url()).toContain(`${account.base}/home`);

  // Closing it takes its entry away again, so back leaves the page.
  await photo(page, "a").click();
  await expect(viewer(page)).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(viewer(page)).toHaveCount(0);
  await expect
    .poll(() => page.evaluate(() => history.state?.over ?? null))
    .toBeNull();
  expect(await page.evaluate(() => history.length)).toBe(length + 1);
  expect(loads).toEqual([]);
  await page.goBack();
  await expect(page).toHaveURL(/\/$/);
});

test("above another dialog, only the viewer closes", async ({
  page,
  misskeys: [server],
}) => {
  await open(page, server, [{ id: "a" }]);
  // As if the note were in one.
  await page.locator(".notes").evaluate((notes) => {
    const dialog = document.createElement("dialog");
    dialog.id = "below";
    notes.before(dialog);
    dialog.append(notes);
    dialog.showModal();
  });
  const below = page.locator("#below");
  for (const close of [
    () => page.keyboard.press("Escape"),
    () => page.goBack(),
  ]) {
    await below.getByRole("link", { name: "About a" }).click();
    await expect(viewer(page)).toBeVisible();
    await close();
    await expect(viewer(page)).toHaveCount(0);
    await expect(below).toHaveJSProperty("open", true);
    await expect(below.getByRole("link", { name: "About a" })).toBeFocused();
    await expect
      .poll(() => page.evaluate(() => history.state?.over ?? null))
      .toBeNull();
  }
  await page.keyboard.press("Escape");
  await expect(below).toHaveJSProperty("open", false);
});

test("only the shown photo and its neighbours load", async ({
  page,
  misskeys: [server],
}) => {
  const asked: string[] = [];
  page.on("request", (request) => {
    const { pathname, search } = new URL(request.url());
    if (pathname.startsWith("/media/photo")) asked.push(search.slice(1));
  });
  const files = ["a", "b", "c", "d"].map((id) => ({ id }));
  await open(page, server, [...files, { id: "e", sensitive: true }]);
  expect(asked.filter((name) => !name.endsWith("-small"))).toEqual([]);
  await photo(page, "a").click();
  await expect(shown(page).getByRole("img", { name: "About a" })).toBeVisible();
  await expect.poll(() => asked).toContain("b");
  expect(asked).not.toContain("c");

  await page.keyboard.press("End");
  const cover = shown(page).getByRole("button", { name: "Sensitive image" });
  await expect(cover).toBeVisible();
  await expect.poll(() => asked).toContain("d");
  expect(asked.filter((name) => name.startsWith("e"))).toEqual([]);
  await cover.click();
  await expect(shown(page).getByRole("img", { name: "About e" })).toBeVisible();
  expect(asked).toContain("e");
  // The keys still work, though the button that had the focus is gone.
  await page.keyboard.press("ArrowLeft");
  await expect(place(page)).toHaveText("4 of 5");
  await page.keyboard.press("Escape");
  await expect(photo(page, "e")).toBeVisible();
});

test("slow and missing files say so", async ({ page, misskeys: [server] }) => {
  let answer = () => {};
  const answered = new Promise<void>((resolve) => {
    answer = resolve;
  });
  await page.route(/photo\.svg\?slow$/, async (route) => {
    await answered;
    await route.continue();
  });
  await open(page, server, [
    { id: "slow" },
    { id: "gone", url: `${server.url}/media/none.svg` },
    {
      id: "nothing",
      url: `${server.url}/media/none.svg`,
      thumbnailUrl: `${server.url}/media/none.png`,
    },
    {
      id: "film",
      type: "video/webm",
      url: `${server.url}/media/none.webm`,
    },
  ]);
  await photo(page, "slow").click();
  await expect(shown(page).getByText("Loading...")).toBeVisible();
  const preview = shown(page).locator("img").first();
  await expect(preview).toHaveJSProperty("complete", true);
  const box = await preview.boundingBox();
  answer();
  await expect(shown(page).getByText("Loading...")).toHaveCount(0);
  await expect(shown(page).locator("img")).toHaveCount(1);
  expect(await shown(page).locator("img").boundingBox()).toEqual(box);

  for (const id of ["gone", "nothing", "film"]) {
    await page.keyboard.press("ArrowRight");
    await expect(shown(page)).toContainText("could not be loaded");
    await expect(shown(page).locator("img")).toHaveCount(id === "gone" ? 1 : 0);
    await expect(
      shown(page).getByRole("link", { name: "Open the original" }),
    ).toBeVisible();
  }
});

test("a video keeps its place between the page and the viewer", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  await open(page, server, [
    { id: "film", type: "video/webm" },
    { id: "other", type: "video/webm" },
  ]);
  const inPage = page.locator(".media video").first();
  const inViewer = shown(page).locator("video");
  const time = (of: typeof inPage) =>
    of.evaluate((video: HTMLVideoElement) => video.currentTime);
  const paused = (of: typeof inPage) =>
    of.evaluate((video: HTMLVideoElement) => video.paused);

  // A click on the picture opens it, and nothing plays by itself.
  const box = await inPage.boundingBox();
  if (box === null) throw new Error("no video");
  const middle = [box.x + box.width / 2, box.y + box.height / 3] as const;
  await page.mouse.click(...middle);
  await expect(viewer(page)).toBeVisible();
  await expect
    .poll(() => inViewer.evaluate((v: HTMLVideoElement) => v.duration))
    .toBeGreaterThan(9);
  expect(await paused(inViewer)).toBe(true);
  await inViewer.evaluate((video: HTMLVideoElement) => {
    video.currentTime = 4;
  });
  await page.keyboard.press("Escape");
  await expect(viewer(page)).toHaveCount(0);
  await expect.poll(() => time(inPage)).toBe(4);

  // One that plays in the page has its clicks for itself, and goes on in the
  // viewer if its name is clicked.
  await inPage.evaluate((video: HTMLVideoElement) => video.play());
  await expect(page.locator(".film-opener")).toHaveCount(1);
  await expect.poll(() => time(inPage)).toBeGreaterThan(4);
  await page.mouse.click(...middle);
  await expect(viewer(page)).toHaveCount(0);
  await inPage.evaluate((video: HTMLVideoElement) => video.play());
  await page
    .getByRole("main")
    .getByRole("link", { name: "film", exact: true })
    .click();
  await expect(viewer(page)).toBeVisible();
  expect(await paused(inPage)).toBe(true);
  await expect.poll(() => paused(inViewer)).toBe(false);
  expect(await time(inViewer)).toBeGreaterThan(4);

  // It stops when one goes on, and when the viewer closes.
  await page.keyboard.press("ArrowRight");
  await expect(place(page)).toHaveText("2 of 2");
  const videos = viewer(page).locator("video");
  expect(await paused(videos.first())).toBe(true);
  expect(await paused(inViewer)).toBe(true);
  await page.keyboard.press("Escape");
  await expect(viewer(page)).toHaveCount(0);
  expect(await paused(inPage)).toBe(true);
  expect(await time(inPage)).toBeGreaterThan(4);
  expect(serious(problems)).toEqual([]);
});

test("the keys of a video are for its controls", async ({
  page,
  misskeys: [server],
}) => {
  await open(page, server, [
    { id: "a", type: "video/webm" },
    { id: "b", type: "video/webm" },
  ]);
  await page.getByRole("main").getByRole("link", { name: "a" }).last().click();
  await expect(place(page)).toHaveText("1 of 2");
  await shown(page).locator("video").focus();
  await page.keyboard.press("ArrowRight");
  await expect(place(page)).toHaveText("1 of 2");
});

test("if the viewer cannot be loaded, the link leads to the file", async ({
  page,
  context,
  misskeys: [server],
}) => {
  await page.route(/\/assets\/Viewer-.*\.js/, (route) => route.abort());
  await open(page, server, [{ id: "a" }]);
  await photo(page, "a").click();
  await expect(page.getByRole("alert")).toContainText("could not be loaded");
  const [tab] = await Promise.all([
    context.waitForEvent("page"),
    photo(page, "a").click(),
  ]);
  await tab.close();
});

for (const [name, width, height] of [
  ["upright", 360, 740],
  ["on its side", 740, 360],
] as const) {
  test.describe(`a phone ${name}`, () => {
    test.use({ viewport: { width, height }, hasTouch: true, isMobile: true });

    test("swiping goes on, and everything fits", async ({
      page,
      misskeys: [server],
    }) => {
      const long = "A long description of what one sees. ".repeat(30);
      await open(page, server, [
        { id: "a" },
        { id: "b", comment: long },
        { id: "c", type: "video/webm" },
      ]);
      await photo(page, "a").tap();
      await expect(place(page)).toHaveText("1 of 3");
      const touch = await fingers(page);
      const swipe = async (from: number, to: number) => {
        await settled(page);
        await touch("touchStart", [[from, height / 2]]);
        for (let i = 1; i <= 5; i++) {
          const x = from + ((to - from) * i) / 5;
          await touch("touchMove", [[x, height / 2 + i]]);
        }
        await touch("touchEnd", []);
      };
      await swipe(width * 0.7, width * 0.2);
      await expect(place(page)).toHaveText("2 of 3");
      await settled(page);
      for (const part of [
        ".viewer-about",
        ".viewer-bar",
        ".viewer-slide:not([inert]) img",
        ".viewer-next",
      ]) {
        const box = await page.locator(part).boundingBox();
        expect(box?.x).toBeGreaterThanOrEqual(0);
        expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(width);
        expect((box?.y ?? 0) + (box?.height ?? 0)).toBeLessThanOrEqual(height);
        expect(box?.height).toBeGreaterThan(40);
      }
      // Over a video, too.
      await swipe(width * 0.7, width * 0.2);
      await expect(place(page)).toHaveText("3 of 3");
      await swipe(width * 0.7, width * 0.2);
      await expect(place(page)).toHaveText("3 of 3");
      await swipe(width * 0.3, width * 0.8);
      await expect(place(page)).toHaveText("2 of 3");
      // A short way back is no swipe, nor is it a click beside the photo.
      await page.waitForTimeout(450);
      await touch("touchStart", [[100, 80]]);
      await touch("touchMove", [[120, 80]]);
      await page.waitForTimeout(200);
      await touch("touchEnd", []);
      await expect(place(page)).toHaveText("2 of 3");
    });
  });
}

type Touch = "touchStart" | "touchMove" | "touchEnd";

/** Moves fingers on the screen, which Playwright has no function for. */
async function fingers(page: Page) {
  const client = await page.context().newCDPSession(page);
  return (type: Touch, points: [number, number][]) =>
    client.send("Input.dispatchTouchEvent", {
      type,
      touchPoints: points.map(([x, y], id) => ({ x, y, id })),
    });
}
