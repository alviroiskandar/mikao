import { createHmac } from "node:crypto";

import { expect, type Page } from "@playwright/test";
import { decodeQR } from "qr/decode.js";

import { addUser, mikao } from "./servers";
import { openMenu, test } from "./test";

const password = "correct horse battery staple";

/**
 * An authenticator app. mikao takes each code once, and also that of the
 * next step. So a test can use two without waiting. The one before is good
 * as well, but might not be any more when it arrives.
 */
class App {
  private last = 0;
  constructor(private secret: string) {}

  code(): string {
    const now = Math.floor(Date.now() / 30_000);
    this.last = Math.max(this.last + 1, now);
    if (this.last > now + 1) throw new Error("too many codes at once");
    let bits = "";
    for (const letter of this.secret) {
      const value = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567".indexOf(letter);
      bits += value.toString(2).padStart(5, "0");
    }
    const key = Buffer.from(
      (bits.match(/.{8}/g) ?? []).map((byte) => Number.parseInt(byte, 2)),
    );
    const step = Buffer.alloc(8);
    step.writeBigUInt64BE(BigInt(this.last));
    const sum = createHmac("sha1", key).update(step).digest();
    const offset = (sum.at(-1) ?? 0) & 15;
    const number = sum.readUInt32BE(offset) & 0x7fffffff;
    return String(number % 1_000_000).padStart(6, "0");
  }
}

const main = (page: Page) => page.getByRole("main");
const button = (page: Page, name: string) =>
  main(page).getByRole("button", { name, exact: true });
const appField = (page: Page) =>
  page.getByLabel("Code from your authenticator app");

async function enter(page: Page, name: string) {
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Password").fill(password);
  await button(page, "Log in").click();
}

async function logOut(page: Page) {
  await openMenu(page);
  await page.getByRole("button", { name: "Log out" }).click();
  // It loads the front page, which must not get in the way of another.
  await expect(page.locator("h1")).toContainText("side by side");
}

const loggedIn = (page: Page, name: string) =>
  expect(page.getByRole("banner")).toContainText(name);

/** Reads the QR code on the screen, as a camera would. */
async function scan(page: Page): Promise<string> {
  const picture = await page
    .getByRole("img", { name: /^QR code/ })
    .screenshot({ scale: "css" });
  const other = await page.context().newPage();
  const { width, height, data } = await other.evaluate(async (encoded) => {
    const image = new Image();
    image.src = `data:image/png;base64,${encoded}`;
    await image.decode();
    const canvas = document.createElement("canvas");
    canvas.width = image.width;
    canvas.height = image.height;
    const context = canvas.getContext("2d") as CanvasRenderingContext2D;
    context.drawImage(image, 0, 0);
    const { data } = context.getImageData(0, 0, image.width, image.height);
    return { width: image.width, height: image.height, data: [...data] };
  }, picture.toString("base64"));
  await other.close();
  return decodeQR({ width, height, data: Uint8ClampedArray.from(data) });
}

/** Turns the second login step on for whoever sees their settings. */
async function setUp(page: Page) {
  await page.getByText("Set it up", { exact: true }).click();
  await page.getByLabel("Your password").fill(password);
  await button(page, "Continue").click();
  const uri = new URL(await scan(page));
  const secret = uri.searchParams.get("secret") ?? "";
  const app = new App(secret);
  await page.getByLabel("Code from the app").fill(app.code());
  await button(page, "Turn on").click();
  await expect(main(page)).toContainText("The second login step is on.");
  const codes = (await page.locator("pre.secret").innerText()).split("\n");
  return { uri, app, codes };
}

/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

test("setup, login, recovery and turning it off", async ({
  page,
  context,
  problems,
}) => {
  const requests: string[] = [];
  page.on("request", (request) => requests.push(request.url()));
  // Cameras have to read the code in the dark theme as well.
  await page.emulateMedia({ colorScheme: "dark" });
  const name = addUser(password);
  await page.goto("/login?next=/settings/account");
  await enter(page, name);
  await loggedIn(page, name);

  // A wrong password and a wrong code change nothing.
  await page.getByText("Set it up", { exact: true }).click();
  await page.getByLabel("Your password").fill("not my password");
  await button(page, "Continue").click();
  await expect(page.getByRole("alert")).toContainText("is wrong");
  await page.getByLabel("Your password").fill(password);
  await button(page, "Continue").click();
  await page.getByLabel("Code from the app").fill("x");
  await button(page, "Turn on").click();
  await expect(page.getByRole("alert")).toContainText("does not fit");
  await page.reload();
  await expect(main(page)).toContainText("It is off.");

  const { uri, app, codes } = await setUp(page);
  expect(decodeURIComponent(uri.pathname)).toMatch(
    new RegExp(`mikao\\.example:${name}$`),
  );
  expect(uri.searchParams.get("issuer")).toBe("mikao.example");
  expect(codes).toHaveLength(10);
  await expect(main(page)).toContainText("You have 10 recovery codes left");
  // They are shown this once, and leaving takes them away.
  await page.goto("/");
  await page.goBack();
  await expect(main(page)).toContainText("It is on.");
  await expect(page.locator(".secret")).toHaveCount(0);

  // By the app, with the space that many show.
  await logOut(page);
  await page.goto("/login?next=/settings/account");
  await enter(page, name);
  await expect(appField(page)).toBeFocused();
  await expect(page.getByRole("banner")).not.toContainText(name);
  await expect(page.getByRole("alert")).toHaveCount(0);
  expect((await context.cookies()).map((cookie) => cookie.name)).not.toContain(
    "__Host-mikao-session",
  );
  await appField(page).fill("000 000 0");
  await button(page, "Log in").click();
  await expect(page.getByRole("alert")).toContainText("This code is wrong");
  const code = app.code();
  await appField(page).fill(`${code.slice(0, 3)} ${code.slice(3)}`);
  await page.keyboard.press("Enter");
  await expect(page.locator("h1")).toHaveText(`Settings of ${name}`);

  // By a recovery code, which works once.
  for (const works of [true, false]) {
    await logOut(page);
    await page.goto("/login?next=/settings/account");
    await enter(page, name);
    await button(page, "Use a recovery code").click();
    await page.getByLabel("Recovery code").fill(codes[0]?.toLowerCase() ?? "");
    await button(page, "Log in").click();
    if (works) await loggedIn(page, name);
    else await expect(page.getByRole("alert")).toContainText("used already");
    if (!works) break;
    await expect(main(page)).toContainText("You have 9 recovery codes left");
  }
  await page.getByLabel("Recovery code").fill(codes[1] ?? "");
  await button(page, "Log in").click();
  await expect(main(page)).toContainText("You have 8 recovery codes left");

  // New ones replace the old ones.
  await page.getByText("Make new recovery codes").click();
  const renewal = page.locator("details", { hasText: "Make new recovery" });
  await renewal.getByLabel("Your password").fill(password);
  await renewal.getByRole("button", { name: "Use a recovery code" }).click();
  await renewal.getByLabel("Recovery code").fill(codes[2] ?? "");
  await button(page, "Make new codes").click();
  await expect(main(page)).toContainText("You have 10 recovery codes left");
  const renewed = (await page.locator("pre.secret").innerText()).split("\n");
  expect(renewed).toHaveLength(10);
  expect(renewed).not.toContain(codes[3]);

  await page.getByText("Turn the second login step off").click();
  const off = page.locator("details", { hasText: "Turn the second login" });
  await off.getByLabel("Your password").fill(password);
  await off.getByRole("button", { name: "Use a recovery code" }).click();
  await off.getByLabel("Recovery code").fill(codes[3] ?? "");
  await button(page, "Turn off").click();
  await expect(page.getByRole("alert")).toContainText("This code is wrong");
  await off.getByLabel("Recovery code").fill(renewed[0] ?? "");
  await button(page, "Turn off").click();
  await expect(main(page)).toContainText("It is off.");
  await logOut(page);
  await page.goto("/login");
  await enter(page, name);
  await loggedIn(page, name);

  // The secret went to nobody else, not even in an address.
  const { origin } = new URL(page.url());
  for (const url of requests) {
    expect(new URL(url).origin).toBe(origin);
    expect(url).not.toContain(uri.searchParams.get("secret"));
  }
  expect(serious(problems)).toEqual([]);
});

test("the password changes with a code, and few recovery codes are told", async ({
  page,
}) => {
  const name = addUser(password);
  await page.goto("/login?next=/settings/account");
  await enter(page, name);
  const { app, codes } = await setUp(page);
  const other = "another long enough password";
  await page.getByLabel("Current password").fill(password);
  await page.getByLabel(/^New password(At|$)/).fill(other);
  await page.getByLabel("New password again").fill(other);
  await appField(page).first().fill(app.code());
  await button(page, "Change password").click();
  await expect(page.getByRole("status").first()).toContainText("is changed");

  const logIn = (code: string) =>
    page.request.post("/api/v1/login", {
      data: { name, password: other, code },
    });
  for (const code of codes.slice(0, 6)) {
    expect((await logIn(code)).status()).toBe(200);
  }
  await logOut(page);
  await page.goto("/login?next=/settings/connections");
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Password").fill(other);
  await button(page, "Log in").click();
  await button(page, "Use a recovery code").click();
  await page.getByLabel("Recovery code").fill(codes[6] ?? "");
  await button(page, "Log in").click();
  await expect(main(page)).toContainText("You have 3 recovery codes left");
  await button(page, "Continue").click();
  await expect(page).toHaveTitle("Connections - mikao");
});

test("an administrator and the command line turn it off", async ({
  page,
  browser,
  baseURL,
}) => {
  const name = addUser(password);
  const theirs = await (
    await browser.newContext({ baseURL: baseURL ?? "" })
  ).newPage();
  await theirs.goto("/login?next=/settings/account");
  await enter(theirs, name);
  await setUp(theirs);

  const admin = addUser(password, "admin");
  await page.goto("/login");
  await enter(page, admin);
  await loggedIn(page, admin);
  await page.goto(`/admin/users?after=${name.slice(0, -1)}`);
  const row = page.getByRole("row").filter({ hasText: name });
  await expect(row).toContainText("on");
  await row.getByRole("link").click();
  await button(page, "Turn off").click();
  const dialog = page.getByRole("alertdialog");
  await expect(dialog).toContainText("lost their app");
  await dialog.getByRole("button", { name: "Turn off" }).click();
  await expect(button(page, "Turn off")).toHaveCount(0);

  await theirs.goto("/login?next=/settings/account");
  await enter(theirs, name);
  await expect(main(theirs)).toContainText("It is off.");
  await setUp(theirs);
  mikao("user", "disable-totp", name);
  await theirs.goto("/login?next=/settings/account");
  await enter(theirs, name);
  await expect(main(theirs)).toContainText("It is off.");
  await theirs.context().close();
});
