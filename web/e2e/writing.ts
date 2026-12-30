import { expect, type Page } from "@playwright/test";

import { addUser, connect, type Misskey } from "./servers";

// What the tests share that write notes.

const password = "correct horse battery staple";
const all = [
  "read:account",
  "write:notes",
  "write:drive",
  "write:reactions",
  "write:votes",
];

/** Chromium also reports every answer with an error status. */
export const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

export interface Account {
  username: string;
  address: string;
  server: Misskey;
  /** The path of its pages. */
  base: string;
}

/**
 * What every test uses that needs custom emoji, always on the second server:
 * mikao remembers for 15 minutes which ones a server has.
 */
export const thousandsOfEmoji: Record<string, object> = Object.fromEntries(
  Array.from({ length: 6000 }, (_, i) => [
    `e${i}`,
    { category: `Group ${i % 40}`, aliases: [`alias${i}`] },
  ]),
);

let accounts = 0;

/** Logs in a new user with an account on each of the servers. */
export async function start(
  page: Page,
  ...servers: Misskey[]
): Promise<Account[]> {
  const user = addUser(password);
  const made: Account[] = [];
  for (const server of servers) {
    const username = `w${++accounts}`;
    connect(user, server.url, await server.addKey(username, ...all));
    const address = `${username}@${server.host}`;
    made.push({ username, address, server, base: `/a/${address}` });
  }
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL("/");
  return made;
}

/** What an account has posted. */
export const postsBy = async ({ server, username }: Account) =>
  (await server.written()).posts.filter(({ by }) => by === username);

export const text = (page: Page) => page.getByLabel("Text", { exact: true });

/** Says what is on an attached file, in its dialog. */
export async function describeFile(
  page: Page,
  name: string,
  description: string,
) {
  const dialog = await openFile(page, name);
  await dialog.getByLabel(/^(Alt text|Description)/).fill(description);
  await dialog.getByRole("button", { name: "Done" }).click();
}

/** Opens the dialog of an attached file. */
export async function openFile(page: Page, name: string) {
  await page.getByRole("button", { name: `Edit ${name}` }).click();
  return page.getByRole("dialog", { name: /^(Photo|Video|Sound|File)$/ });
}

/** The width and height of what attachCropped leaves of its photo. */
export const croppedSize = 17;

/** Attaches a photo with some name, crops it to a square and describes it. */
export async function attachCropped(
  page: Page,
  name: string,
  description: string,
) {
  const photo = await page.evaluate(() => {
    const canvas = document.createElement("canvas");
    Object.assign(canvas, { width: 40, height: 20 });
    const context = canvas.getContext("2d");
    if (context) context.fillStyle = "teal";
    context?.fillRect(0, 0, 40, 20);
    return canvas.toDataURL("image/png").split(",")[1] ?? "";
  });
  await page.getByLabel("Attach files").setInputFiles({
    ...{ name, mimeType: "image/png", buffer: Buffer.from(photo, "base64") },
  });
  const dialog = await openFile(page, name);
  await dialog.getByLabel("Alt text").fill(description);
  await dialog.getByRole("button", { name: "Crop" }).click();
  const view = page.getByRole("dialog", { name: "Crop the photo" });
  await view.getByRole("button", { name: "Square" }).click();
  await expect(view).toContainText(`${croppedSize} × ${croppedSize} pixels`);
  await view.getByRole("button", { name: "Crop" }).click();
  await expect(dialog.getByRole("button", { name: "Undo" })).toBeVisible();
  await dialog.getByRole("button", { name: "Done" }).click();
}
