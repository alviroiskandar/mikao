import { expect, type Page } from "@playwright/test";

import { addUser, type Misskey, mikao } from "./servers";
import { test } from "./test";

// So that the servers can send the browser back to where it is.
test.use({ origin: "" });

const password = "correct horse battery staple";

async function logIn(page: Page, name: string) {
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
}

async function open(page: Page, path: string, name = addUser(password)) {
  await page.goto(`/login?next=${path}`);
  await logIn(page, name);
  await page.waitForURL(path);
  return name;
}

/** Enters an access token on the page of the connections. */
async function connect(page: Page, server: Misskey, key: string) {
  await page.getByText("Enter an access token instead").click();
  const form = page.locator("form").filter({
    has: page.getByRole("button", { name: "Connect", exact: true }),
  });
  await form.getByLabel("Misskey server").fill(server.url);
  await form.getByLabel("Access token").fill(key);
  await form.getByRole("button", { name: "Connect" }).click();
  await expect(page.getByRole("status")).toContainText("is connected.");
  await page.getByText("Enter an access token instead").click();
}

/** Approves mikao on the page of the server. */
async function approve(page: Page, username: string) {
  await expect(page).toHaveTitle("Approval");
  await page.getByLabel("Account").fill(username);
  await page.getByRole("button", { name: "Accept" }).click();
}

const all = [
  "read:account",
  "read:following",
  "read:notifications",
  "write:drive",
  "write:following",
  "write:notes",
  "write:notifications",
  "write:reactions",
  "write:votes",
];
const pathOf = (page: Page) => {
  const url = new URL(page.url());
  return url.pathname + url.search;
};
const section = (page: Page, account: string) =>
  page.getByRole("region", { name: account, exact: true });
const summary = (page: Page) => page.getByRole("banner").locator("summary");
/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

test("connecting the first account by approval", async ({
  page,
  baseURL,
  misskeys: [server],
  problems,
}) => {
  await open(page, "/");
  await page.getByRole("link", { name: "Connect your first account" }).click();
  await page.getByLabel("Misskey server").first().fill(server.url);
  await page.getByRole("button", { name: "Continue on the server" }).click();

  await expect(page).toHaveTitle("Approval");
  expect(page.url()).toContain(`${server.url}/miauth/`);
  const session = new URL(page.url()).pathname.split("/").at(-1) ?? "";
  const requests: Promise<Record<string, string>>[] = [];
  page.on("request", (request) => {
    if (request.url().startsWith(baseURL ?? "")) {
      requests.push(request.allHeaders());
    }
  });
  await approve(page, "alice");

  // Nothing has happened yet, and the secret is out of the URL.
  await expect(page).toHaveTitle("Connect an account - mikao");
  await expect.poll(() => pathOf(page)).toBe("/settings/connections/miauth");
  await expect(summary(page)).toHaveCount(0);
  await page.getByRole("button", { name: "Connect the account" }).click();
  const account = `alice@${server.host}`;
  await expect(page.locator("h1")).toHaveText(`${account} is connected`);
  await expect(summary(page)).toHaveText("Your accounts");
  const headers = await Promise.all(requests);
  expect(headers.length).toBeGreaterThan(3);
  expect(headers.filter(({ referer }) => referer?.includes(session))).toEqual(
    [],
  );

  // Coming back to the page finds nothing to do.
  await page.getByRole("link", { name: "Open the account" }).click();
  await expect(page).toHaveTitle(`${account}: Home - mikao`);
  await expect(summary(page)).toHaveText(account);
  await page.goBack();
  await expect(page.getByRole("main")).toContainText("nothing to connect");
  expect(serious(problems)).toEqual([]);
});

test("the session of mikao ends before the approval", async ({
  page,
  context,
  misskeys: [server],
}) => {
  const name = await open(page, "/settings/connections");
  await page.getByLabel("Misskey server").first().fill(server.url);
  await page.getByRole("button", { name: "Continue on the server" }).click();
  await expect(page).toHaveTitle("Approval");
  await context.clearCookies();
  await approve(page, "bob");
  await page.getByRole("main").getByRole("link", { name: "Log in" }).click();
  await expect(page).toHaveTitle("Log in - mikao");
  expect(page.url()).not.toContain("session");
  await logIn(page, name);
  await page.getByRole("button", { name: "Connect the account" }).click();
  await expect(page.locator("h1")).toHaveText(
    `bob@${server.host} is connected`,
  );
});

test("two accounts on two servers in two tabs", async ({
  page,
  context,
  misskeys: [first, second],
  problems,
}) => {
  await open(page, "/settings/connections");
  await connect(page, first, await first.addKey("alice", ...all));
  await connect(page, second, await second.addKey("bob", ...all));
  const alice = `alice@${first.host}`;
  const bob = `bob@${second.host}`;

  // A link of the switcher opens a tab like any other link.
  await page.goto(`/a/${alice}/home`);
  await summary(page).click();
  const opened = context.waitForEvent("page");
  const link = page
    .getByRole("navigation", { name: "Accounts" })
    .getByRole("link", { name: bob });
  await link.click({ modifiers: ["ControlOrMeta"] });
  const other = await opened;
  await expect(other).toHaveTitle(`${bob}: Home - mikao`);
  await expect(summary(other)).toHaveText(bob);
  await expect(page).toHaveTitle(`${alice}: Home - mikao`);

  // What happens to one leaves the other alone.
  await other.goto("/settings/connections");
  await section(other, bob)
    .getByRole("button", { name: `Disable ${bob}` })
    .click();
  await expect(section(other, bob)).toContainText("You have disabled");
  await other.goto(`/a/${bob}/home`);
  await expect(other.locator("h1")).toHaveText(`${bob} cannot be used`);
  await page.reload();
  await expect(page.locator("h1")).toHaveText("Home");
  await expect(summary(page)).toHaveText(alice);

  // Switching in place, and back.
  await summary(page).click();
  await link.click();
  await expect(page.locator("h1")).toHaveText(`${bob} cannot be used`);
  await page.goBack();
  await expect(page.locator("h1")).toHaveText("Home");
  await expect(summary(page)).toHaveText(alice);

  await other.getByRole("link", { name: "Go to your connections" }).click();
  await section(other, bob)
    .getByRole("button", { name: `Enable ${bob}` })
    .click();
  await expect(other.getByRole("status")).toHaveText(`${bob} is enabled.`);
  await other.goto(`/a/BOB@${second.host}/home?x=1`);
  expect(pathOf(other)).toBe(`/a/${bob}/home?x=1`);
  await expect(other.locator("h1")).toHaveText("Home");
  expect(serious(problems)).toEqual([]);
});

test("a key that is refused, replaced and left behind", async ({
  page,
  misskeys: [server],
}) => {
  await open(page, "/settings/connections");
  const key = await server.addKey("carol", "read:account");
  await connect(page, server, key);
  const account = `carol@${server.host}`;
  const mine = section(page, account);
  await expect(mine).toContainText("post, renote and delete notes");

  await server.revoke(key);
  await mine.getByRole("button", { name: `Check ${account}` }).click();
  await expect(mine).toContainText("no longer accepts the access token");
  await mine.getByRole("button", { name: /^Approve mikao again/ }).click();
  await approve(page, "carol");
  await page.getByRole("button", { name: "Connect the account" }).click();
  await page.getByRole("link", { name: "Go to your connections" }).click();
  await expect(mine).not.toContainText("access token does not allow");

  await server.setDown(true);
  try {
    await mine.getByRole("button", { name: `Check ${account}` }).click();
    await expect(mine.getByRole("alert")).toContainText("at the moment");
    await mine.getByRole("button", { name: "Remove" }).click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByRole("button", { name: "Remove" }).click();
    await expect(page.getByRole("status")).toContainText("may still be valid");
    await expect(mine).toHaveCount(0);
  } finally {
    await server.setDown(false);
  }
});

test("an administrator disables a connection", async ({
  page,
  browser,
  baseURL,
  misskeys: [server],
  problems,
}) => {
  const owner = await open(page, "/settings/connections");
  await connect(page, server, await server.addKey("dave", ...all));
  const account = `dave@${server.host}`;

  const admin = addUser(password);
  mikao("user", "set-role", admin, "admin");
  const context = await browser.newContext({ baseURL: baseURL ?? "" });
  const theirs = await context.newPage();
  await open(theirs, "/admin/connections", admin);
  const row = theirs.getByRole("row").filter({ hasText: owner });
  await row.getByRole("button", { name: /^Disable/ }).click();
  await expect(row).toContainText("disabled by an administrator");
  const response = await theirs.goto(`/a/${account}/home`);
  expect(response?.status()).toBe(404);

  await page.goto(`/a/${account}/home`);
  await expect(page.getByRole("main")).toContainText("Only an administrator");
  await page.getByRole("link", { name: "Go to your connections" }).click();
  await expect(section(page, account)).toContainText("Only an administrator");
  await expect(section(page, account).getByRole("button")).toHaveCount(0);
  await context.close();
  expect(serious(problems)).toEqual([]);
});
