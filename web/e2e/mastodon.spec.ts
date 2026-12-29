import { lookup } from "node:dns/promises";
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { type Browser, expect, type Page } from "@playwright/test";

import { addUser } from "./servers";
import { test } from "./test";

// "make test-mastodon-web" runs this against the local Mastodon instances.
// internal/mastodontest/seed.go has their posts and filters.

interface Instance {
  name: string;
  url: string;
  users: { id: string; username: string; token: string }[];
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

test("accounts on real Mastodon servers are connected, read and removed", async ({
  page,
  browser,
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

  for (const instance of instances) {
    const { url } = instance;
    const address = `alice@${new URL(url).host}`;
    // Before mikao asks for the first time, as it keeps the number for a while.
    await act(page, instance, "alice", "POST", "/api/v1/markers", {
      "notifications[last_read_id]": "1",
    });
    const begin = async () => {
      await page.getByLabel(/^Server/).fill(url);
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
    await readAccount(page, address);
    await readWithoutScript(browser, page, address);
    await beNotified(page, address);
    await follow(page, address, instance);
    await page.goto("/settings/connections");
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
  // One page of each account is refused, which the browser tells, too.
  const refused =
    "Failed to load resource: the server responded with a status of 403 (Forbidden)";
  expect(problems.filter((text) => !text.includes("mastodon"))).toEqual(
    instances.map(() => refused),
  );
});

const post = (page: Page, text: string) =>
  page.locator("article").filter({ hasText: text }).first();

async function readAccount(page: Page, address: string) {
  const main = page.getByRole("main");
  await page.goto(`/a/${address}/home`);
  await expect(main).toContainText("Hello from alice!");
  await expect(
    page.getByRole("navigation", { name: "This account" }),
  ).toHaveText(/^TimelinesNotifications.*Profile$/);
  for (const name of ["Reply", "Boost", "Like", "Vote", "Follow"]) {
    await expect(main.getByRole("button", { name, exact: true })).toHaveCount(
      0,
    );
  }
  // Of a filter that covers, and one that hides.
  const covered = "This matches the sample filter that covers.";
  await expect(main).not.toContainText("sample filter that");
  const notice = main
    .locator(".filtered")
    .filter({ hasText: "This post matches your filter Sample cover" });
  await notice.first().getByRole("button", { name: "Show it" }).click();
  await expect(main).toContainText(covered);
  await expect(main).not.toContainText("Sample hiding");

  // A thread, with a picture behind a warning. The policy lets it load.
  // It shows inside the replies to it.
  const top = page
    .locator("article.embedded")
    .filter({ hasText: "A sample picture inside" })
    .first();
  await expect(page.locator("img[alt='A sample picture']")).toHaveCount(0);
  await top.locator("header a:has(time)").click();
  await expect(page.locator("h1")).toHaveText("Post");
  await main
    .getByRole("button", { name: /^Show content/ })
    .first()
    .click();
  await expect(main).toContainText("A thread with a picture.");
  await main.getByRole("button", { name: "Sensitive image" }).click();
  const image = page.getByRole("img", { name: "A sample picture" });
  await expect
    .poll(() => image.evaluate((i: HTMLImageElement) => i.naturalWidth))
    .toBeGreaterThan(0);
  await expect(main).toContainText("A reply in the sample thread.");
  await expect(main).not.toContainText("sample filter that hides");

  await page.goto(`/a/${address}/users/BOB`);
  expect(page.url()).toMatch(/\/users\/bob$/);
  await expect(main).toContainText("This account follows them.");
  await page.getByRole("link", { name: /^Followers/ }).click();
  await expect(main).toContainText("@alice");

  await page.goto(`/a/${address}/compose`);
  await expect(page.locator("h1")).toHaveText("Not possible yet");
}

/** Has a user of the instance do something without mikao. */
async function act(
  page: Page,
  { url, users }: Instance,
  who: string,
  method: string,
  path: string,
  form: Record<string, string> = {},
) {
  const token = users.find(({ username }) => username === who)?.token;
  const headers = { Authorization: `Bearer ${token}` };
  const answer = await page.request.fetch(url + path, {
    method,
    headers,
    form,
  });
  expect(answer.status(), `${method} ${path}`).toBe(200);
}

/** The samples have some notifications, which are unread at first. */
async function beNotified(page: Page, address: string) {
  await page.goto(`/a/${address}/home`);
  const link = page
    .getByRole("navigation", { name: "This account" })
    .getByRole("link", { name: /^Notifications/ });
  await expect(link).toContainText("unread");
  await link.click();
  const main = page.getByRole("main");
  await expect(page.locator("h1")).toHaveText("Notifications");
  await expect(main).toContainText("bob favourited your post");
  await expect(main).toContainText("bob boosted your post");
  await expect(main).toContainText("bob replied to you");
  await expect(link).not.toContainText("unread");
  // So it is for the server, too.
  await page.reload();
  await expect(main).toContainText("bob favourited your post");
  await expect(link).not.toContainText("unread");
}

async function follow(page: Page, address: string, instance: Instance) {
  const main = page.getByRole("main");
  const idOf = (name: string) =>
    instance.users.find(({ username }) => username === name)?.id ?? "";
  const lock = (locked: boolean) =>
    act(
      page,
      instance,
      "alice",
      "PATCH",
      "/api/v1/accounts/update_credentials",
      { locked: String(locked) },
    );
  const dave = (what: string) =>
    act(
      page,
      instance,
      "dave",
      "POST",
      `/api/v1/accounts/${idOf("alice")}/${what}`,
    );
  await act(
    page,
    instance,
    "alice",
    "POST",
    `/api/v1/accounts/${idOf("dave")}/unfollow`,
  );
  await dave("unfollow");

  await page.goto(`/a/${address}/users/dave`);
  await main.getByRole("button", { name: "Follow", exact: true }).click();
  await expect(main).toContainText("This account follows them.");
  await main.getByRole("button", { name: "Unfollow" }).click();
  const dialog = page.getByRole("alertdialog");
  await dialog.getByRole("button", { name: "Unfollow" }).click();
  await expect(
    main.getByRole("button", { name: "Follow", exact: true }),
  ).toBeVisible();

  await lock(true);
  try {
    await dave("follow");
    await page.goto(`/a/${address}/follow-requests`);
    await expect(main).toContainText("@dave");
    await main.getByRole("button", { name: "Accept" }).click();
    await expect(main).toContainText("They follow this account now.");
    await page.goto(`/a/${address}/users/dave`);
    await expect(main).toContainText("They follow this account.");
  } finally {
    await dave("unfollow");
    await lock(false);
  }
}

/** Everything but what is covered shows without the script, too. */
async function readWithoutScript(
  browser: Browser,
  reader: Page,
  address: string,
) {
  const { origin } = new URL(reader.url());
  const { cookies } = await reader.context().storageState();
  const other = await browser.newContext({
    javaScriptEnabled: false,
    ignoreHTTPSErrors: true,
    storageState: { cookies, origins: [] },
  });
  const page = await other.newPage();
  await page.goto(`${origin}/a/${address}/home`);
  await expect(post(page, "A tag and a link:")).toContainText("#mikao");
  await expect(
    page.getByRole("link", { name: "https://example.com/a/long/path" }),
  ).toHaveAttribute("rel", /noreferrer/);
  await other.close();
}
