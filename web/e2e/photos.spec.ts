import { expect, type Page } from "@playwright/test";

import { test } from "./test";
import {
  type Account,
  openFile,
  postsBy,
  serious,
  start,
  text,
} from "./writing";

const colors = {
  red: [220, 30, 30],
  green: [30, 160, 40],
  blue: [30, 50, 220],
  yellow: [230, 220, 40],
} as const;
type Color = keyof typeof colors;

/** Draws a photo whose quarters have colors, from the top left on by rows. */
const paint = async (
  page: Page,
  type: string,
  quarters: (Color | null)[],
  width = 400,
  height = 200,
) =>
  Buffer.from(
    await page.evaluate(
      async ({ type, quarters, width, height }) => {
        const canvas = document.createElement("canvas");
        Object.assign(canvas, { width, height });
        const context = canvas.getContext("2d");
        quarters.forEach((color, i) => {
          if (!context || !color) return;
          context.fillStyle = `rgb(${color.join(" ")})`;
          const [x, y] = [((i % 2) * width) / 2, i > 1 ? height / 2 : 0];
          context.fillRect(x, y, width / 2, height / 2);
        });
        return canvas.toDataURL(type, 0.95).split(",")[1] ?? "";
      },
      {
        ...{ type, width, height },
        quarters: quarters.map((name) => name && colors[name]),
      },
    ),
    "base64",
  );

/** Writes into a JPEG that the camera was held on its side. */
function turned(jpeg: Buffer): Buffer {
  const tiff = Buffer.from(
    // One entry: the orientation, 6, which means a quarter to the right.
    "4d4d002a00000008000101120003000000010006000000000000",
    "hex",
  );
  const content = Buffer.concat([Buffer.from("Exif\0\0"), tiff]);
  const head = Buffer.from([0xff, 0xe1, 0, content.length + 2]);
  return Buffer.concat([jpeg.subarray(0, 2), head, content, jpeg.subarray(2)]);
}

/** Reads a photo: its size, and the colors in the middle of its quarters. */
const look = (page: Page, photo: Buffer) =>
  page.evaluate(
    async ({ base64, colors }) => {
      const bytes = Uint8Array.from(atob(base64), (c) => c.charCodeAt(0));
      const image = await createImageBitmap(new Blob([bytes]));
      const canvas = document.createElement("canvas");
      const { width, height } = image;
      Object.assign(canvas, { width, height });
      const context = canvas.getContext("2d", { willReadFrequently: true });
      context?.drawImage(image, 0, 0);
      const quarters = [
        [1, 1],
        [3, 1],
        [1, 3],
        [3, 3],
      ].map(([x = 0, y = 0]) => {
        const at = [(x * width) / 4, (y * height) / 4].map(Math.floor);
        const data = context?.getImageData(at[0] ?? 0, at[1] ?? 0, 1, 1).data;
        if (!data || data[3] === 0) return null;
        const near = Object.entries(colors).find(([, color]) =>
          color.every((value, i) => Math.abs(value - (data[i] ?? 0)) < 25),
        );
        return near?.[0] ?? String(data);
      });
      return { width, height, quarters };
    },
    { base64: photo.toString("base64"), colors },
  );

/** What a server has got from an account, the oldest first. */
async function filesOf({ server, username }: Account) {
  const files = (await server.written()).files.filter(
    ({ by }) => by === username,
  );
  return Promise.all(
    files.map(async (file) => {
      const answer = await fetch(`${server.url}/media/files/${file.id}`);
      return { ...file, content: Buffer.from(await answer.arrayBuffer()) };
    }),
  );
}

const attach = (page: Page, name: string, mimeType: string, buffer: Buffer) =>
  page.getByLabel("Attach files").setInputFiles({ name, mimeType, buffer });
const cropView = (page: Page) =>
  page.getByRole("dialog", { name: "Crop the photo" });
const thumbs = (page: Page) =>
  page.getByRole("list", { name: "Attached files" });

test("a photo is cropped for two accounts, and nobody gets the rest", async ({
  page,
  misskeys,
  problems,
}) => {
  const [ali, bo] = (await start(page, ...misskeys)) as [Account, Account];
  await page.goto(`${ali.base}/compose`);
  await text(page).fill("Look");
  const photo = turned(
    await paint(page, "image/jpeg", ["red", "green", "blue", "yellow"]),
  );
  // As the camera meant it, it is 200 pixels wide and 400 high.
  await attach(page, "sun.jpg", "image/jpeg", photo);
  await expect(thumbs(page).locator("canvas")).toBeVisible();
  const dialog = await openFile(page, "sun.jpg");
  await dialog.getByLabel("Alt text").fill("Four colors");
  await dialog.getByRole("button", { name: "Crop" }).click();
  await expect(cropView(page)).toContainText("160 × 320 pixels");
  // Escape leads back to the photo, and not further.
  await page.keyboard.press("Escape");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Crop" })).toBeFocused();
  await dialog.getByRole("button", { name: "Crop" }).click();
  await cropView(page).getByRole("button", { name: "Crop" }).click();
  await expect(dialog.getByRole("button", { name: "Undo" })).toBeVisible();
  await dialog.getByRole("button", { name: "Done" }).click();
  await expect(thumbs(page).getByRole("button").first()).toBeFocused();

  await page.getByText("Post from other accounts too").click();
  await page.getByRole("checkbox", { name: bo.address }).check();
  await page.getByRole("button", { name: "Post as 2 accounts" }).click();
  await expect(text(page)).toHaveValue("");
  for (const [account, count] of [
    [ali, 2],
    [bo, 1],
  ] as const) {
    const files = await filesOf(account);
    expect(files).toHaveLength(count);
    const [posted] = await postsBy(account);
    const file = files.at(-1);
    expect(posted?.fileIds).toEqual([file?.id]);
    expect(file).toMatchObject({ name: "sun.jpg", comment: "Four colors" });
    const content = file?.content ?? Buffer.alloc(0);
    expect(await look(page, content)).toEqual({
      ...{ width: 160, height: 320 },
      quarters: ["blue", "red", "yellow", "green"],
    });
    // Neither the place nor a small copy of the whole is left in it.
    expect(content.includes("Exif")).toBe(false);
  }
  expect(serious(problems)).toEqual([]);
});

test("a frame follows the mouse and keeps its shape", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/compose`);
  // Half of it is transparent, which only some kinds of pictures can be.
  const photo = await paint(page, "image/png", ["red", null, "blue", null]);
  await attach(page, "half.png", "image/png", photo);
  const dialog = await openFile(page, "half.png");
  await dialog.getByRole("button", { name: "Crop" }).click();
  const view = cropView(page);
  const canvas = await view.locator("canvas").boundingBox();
  if (!canvas) throw new Error("no photo");
  const drag = async (name: string, x: number, y: number) => {
    const box = await view.getByRole("button", { name }).boundingBox();
    const at = {
      x: (box?.x ?? 0) + (box?.width ?? 0) / 2,
      y: (box?.y ?? 0) + (box?.height ?? 0) / 2,
    };
    await page.mouse.move(at.x, at.y);
    await page.mouse.down();
    await page.mouse.move(at.x + x, at.y + y, { steps: 4 });
    await page.mouse.up();
  };
  await drag("Top left corner", -canvas.width, -canvas.height);
  await drag("Bottom right corner", canvas.width, canvas.height);
  await expect(view).toContainText("400 × 200 pixels");
  // That is all of it.
  await expect(view.getByRole("button", { name: "Crop" })).toBeDisabled();
  await view.getByRole("button", { name: "Square" }).click();
  await expect(view).toContainText("170 × 170 pixels");
  await drag("Frame", -canvas.width, 0);
  await drag("Bottom right corner", canvas.width, canvas.height);
  await expect(view).toContainText("185 × 185 pixels");
  await view.getByRole("button", { name: "Crop" }).click();
  await expect(dialog.getByRole("button", { name: "Undo" })).toBeVisible();
  const [, file] = await filesOf(account);
  expect(file?.type).toBe("image/png");
  expect(await look(page, file?.content ?? Buffer.alloc(0))).toEqual({
    ...{ width: 185, height: 185 },
    quarters: ["red", "red", "blue", "blue"],
  });
});

test("a photo shows after a reload, and cannot be cropped then", async ({
  page,
  misskeys: [server],
}) => {
  const [account] = (await start(page, server)) as [Account];
  await page.goto(`${account.base}/compose`);
  const photo = await paint(page, "image/png", ["red", "red", "blue", "blue"]);
  await attach(page, "sun.png", "image/png", photo);
  await expect(thumbs(page)).toContainText("+ ALT");
  page.on("dialog", (dialog) => dialog.accept());
  await page.reload();
  await expect
    .poll(() =>
      thumbs(page)
        .locator("img")
        .evaluate((image: HTMLImageElement) => image.naturalWidth),
    )
    .toBe(400);
  const dialog = await openFile(page, "sun.png");
  await expect(dialog).toContainText("attach the photo again");
  await expect(dialog.getByRole("button", { name: "Crop" })).toHaveCount(0);
  // The enter key sends nothing from in here.
  await dialog.getByLabel(/^Sensitive/).check();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  expect(await postsBy(account)).toEqual([]);
});

test("the dialog of a photo lies over that of a reply", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const [account] = (await start(page, server)) as [Account];
  await server.addNotes({
    ...{ by: "uma", onlyFor: account.username, text: "Show me" },
  });
  await page.setViewportSize({ width: 360, height: 740 });
  await page.goto(`${account.base}/home`);
  const note = page.locator("[data-anchor]").filter({ hasText: "Show me" });
  await note.getByRole("button", { name: "Reply" }).click();
  const reply = page.getByRole("dialog", { name: "Reply" });
  const photo = await paint(page, "image/png", ["red", "red", "blue", "blue"]);
  await attach(page, "sun.png", "image/png", photo);
  await expect(thumbs(page)).toContainText("+ ALT");
  const dialog = await openFile(page, "sun.png");
  await dialog.getByRole("button", { name: "Crop" }).click();
  await expect(cropView(page)).toBeVisible();
  // A click beside it leads back, too.
  await page.mouse.click(180, 5);
  await expect(dialog).toBeVisible();
  await dialog.getByLabel("Alt text").fill("A sun");
  await page.mouse.click(180, 5);
  await expect(dialog).toHaveCount(0);
  await expect(reply).toBeVisible();
  await expect(thumbs(page)).toContainText("ALT");
  await expect(thumbs(page)).not.toContainText("+ ALT");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(
    360,
  );
  expect(serious(problems)).toEqual([]);
});
