import { lookup } from "node:dns/promises";
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { expect } from "@playwright/test";

import { addUser } from "./servers";
import { test } from "./test";

// "make test-mastodon-web" runs this against the local Mastodon instances,
// with a mikao that is built for it.

interface Instance {
  name: string;
  url: string;
}

const state = process.env.MIKAO_MASTODON_STATE;
const read = (name: string) => readFileSync(join(state ?? "", name), "utf8");
const instances: Instance[] = state
  ? JSON.parse(read("credentials.json")).instances
  : [];

// Chromium takes every name below localhost for its own machine.
const addresses = await Promise.all(
  instances.map(async ({ url }) => {
    const { hostname } = new URL(url);
    const { address } = await lookup(hostname, 4);
    return `MAP ${hostname} ${address}`;
  }),
);

test.use({
  origin: "",
  misskeyHosts: instances.map(({ url }) => new URL(url).host),
  launchOptions: { args: [`--host-resolver-rules=${addresses.join()}`] },
  // The certificates are of the instances' own authority.
  ignoreHTTPSErrors: true,
});
test.setTimeout(120_000);

const password = "correct horse battery staple";
const back = "/settings/connections/miauth";

test("accounts on real Mastodon servers are connected and removed", async ({
  page,
  problems,
}) => {
  expect(instances.length).toBeGreaterThan(0);
  await page.goto("/login?next=/settings/connections");
  await page.getByLabel("Name").fill(addUser(password));
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await expect(page).toHaveTitle("Connections - mikao");
  const mikao = new URL(page.url()).origin;

  /** The codes that came back, and all else that the browser has told. */
  const codes: string[] = [];
  const told: string[] = [];
  page.on("request", (request) => {
    const { origin, pathname, search, searchParams } = new URL(request.url());
    if (origin === mikao && pathname === back && search) {
      codes.push(...searchParams.getAll("code"));
      return;
    }
    told.push(request.url(), request.headers().referer ?? "");
  });

  for (const { url } of instances) {
    const address = `alice@${new URL(url).host}`;
    const begin = async () => {
      await page.getByLabel("Misskey server").first().fill(url);
      await page
        .getByRole("button", { name: "Continue on the server" })
        .click();
    };
    await begin();
    await page.locator("[name='user[email]']").fill("alice@example.com");
    await page.locator("[name='user[password]']").fill(read("password").trim());
    await page.getByRole("button", { name: "Log in" }).click();

    // Not this time.
    await page.getByRole("button", { name: "Deny" }).click();
    await expect(page.getByRole("alert")).toHaveText(
      "You have not approved mikao on your server.",
    );
    expect(page.url()).toBe(mikao + back);
    await page.getByRole("link", { name: "Go to your connections" }).click();
    await begin();
    await page.getByRole("button", { name: "Authorize" }).click();
    const connect = page.getByRole("button", { name: "Connect the account" });
    await expect(connect).toBeVisible();
    expect(page.url()).toBe(mikao + back);
    // It is still there after loading the page again.
    await page.reload();
    await connect.click();
    await expect(page.locator("h1")).toHaveText(`${address} is connected`);
    expect(await page.evaluate(() => sessionStorage.length)).toBe(0);

    await page.getByRole("link", { name: "Go to your connections" }).click();
    const item = page.getByRole("region", { name: address });
    await item.getByRole("button", { name: `Check ${address}` }).click();
    await expect(page.getByRole("status").first()).toContainText(
      `The server accepts the access token of ${address}.`,
    );
    await item.getByText("Replace the access token").click();
    await item
      .getByRole("button", { name: `Approve mikao again for ${address}` })
      .click();
    await page.getByRole("button", { name: "Authorize" }).click();
    await connect.click();
    await expect(page.locator("h1")).toHaveText(`${address} is connected`);
    await page.getByRole("link", { name: "Go to your connections" }).click();
    await item.getByRole("button", { name: "Remove" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByRole("button", { name: "Remove" }).click();
    const status = page.getByRole("status").first();
    await expect(status).toContainText(`${address} is removed.`);
    await expect(status).not.toContainText("may still be");
  }

  expect(codes).toHaveLength(2 * instances.length);
  for (const code of codes) {
    expect(told.filter((text) => text.includes(code))).toEqual([]);
  }
  expect(problems.filter((text) => !text.includes("mastodon"))).toEqual([]);
});
