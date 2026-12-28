import { randomUUID } from "node:crypto";
import { lookup } from "node:dns/promises";
import { readFileSync } from "node:fs";

import { type BrowserContext, expect } from "@playwright/test";

import { addUser } from "./servers";
import { test } from "./test";

// "make test-misskey-web" runs this against the local Misskey instances.

interface Instance {
  name: string;
  url: string;
  admin: { nativeToken: string };
}

const file = process.env.MIKAO_MISSKEY_CREDENTIALS;
const instances: Instance[] = file
  ? JSON.parse(readFileSync(file, "utf8")).instances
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
});
test.setTimeout(60_000);

const password = "correct horse battery staple";

async function call(at: Instance, token: string, endpoint: string, body = {}) {
  const response = await fetch(`${at.url}/api/${endpoint}`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error(`${endpoint}: ${await response.text()}`);
  return response.status === 204 ? undefined : response.json();
}

interface Account {
  id: string;
  username: string;
  token: string;
}

/** Makes an account, which is logged in on the pages of the instance. */
async function addAccount(at: Instance, context: BrowserContext) {
  const account: Account = await call(
    at,
    at.admin.nativeToken,
    "admin/accounts/create",
    { username: `t_${randomUUID().slice(0, 8)}`, password },
  );
  // Without the limit of Misskey on logins. This is where its pages keep
  // who is logged in.
  const stored = {
    ...(await call(at, account.token, "i")),
    token: account.token,
  };
  await context.addInitScript(
    ([origin, value]) => {
      if (location.origin === origin) localStorage.setItem("account", value);
    },
    [new URL(at.url).origin, JSON.stringify(stored)] as const,
  );
  return account;
}

test("approval on real servers, and an account of each in a tab", async ({
  page,
  context,
}) => {
  expect(instances.length).toBeGreaterThan(1);
  await page.goto("/login?next=/settings/connections");
  await page.getByLabel("Name").fill(addUser(password));
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await expect(page).toHaveTitle("Connections - mikao");

  const made: [Instance, Account][] = [];
  try {
    for (const at of instances) {
      const account = await addAccount(at, context);
      made.push([at, account]);
      await page.goto("/settings/connections");
      await page.getByLabel("Misskey server").first().fill(at.url);
      await page
        .getByRole("button", { name: "Continue on the server" })
        .click();

      await page.getByText(`@${account.username}`).first().click();
      await page.getByRole("button", { name: "Continue" }).click();
      await page.getByRole("button", { name: "Accept" }).click();

      await page.getByRole("button", { name: "Connect the account" }).click();
      const address = `${account.username}@${new URL(at.url).host}`;
      await expect(page.locator("h1")).toHaveText(`${address} is connected`);
      // It got every permission that mikao asked for.
      await expect(page.getByRole("main")).not.toContainText("does not allow");
    }

    const tabs = [page, await context.newPage()];
    const addresses = made.map(
      ([at, { username }]) => `${username}@${new URL(at.url).host}`,
    );
    for (const [i, tab] of tabs.entries()) {
      await tab.goto(`/a/${addresses[i]}/home`);
    }
    for (const [i, tab] of tabs.entries()) {
      await tab.reload();
      await expect(tab).toHaveTitle(`${addresses[i]}: Home - mikao`);
    }
  } finally {
    for (const [at, { id }] of made) {
      const token = at.admin.nativeToken;
      await call(at, token, "admin/delete-account", { userId: id });
    }
  }
});
