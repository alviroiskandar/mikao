import { expect, type Page } from "@playwright/test";

import { addUser, connect, type Misskey } from "./servers";
import { test } from "./test";

const password = "correct horse battery staple";

/** Chromium also reports every answer with an error status. */
const serious = (problems: string[]) =>
  problems.filter((text) => !text.startsWith("Failed to load resource"));

let accounts = 0;

/** Logs in a new user with an account, and returns the account's name. */
async function start(page: Page, server: Misskey) {
  const user = addUser(password);
  const username = `v${++accounts}`;
  const permissions = ["read:account", "read:following", "write:following"];
  connect(user, server.url, await server.addKey(username, ...permissions));
  await page.goto("/login");
  await page.getByLabel("Name").fill(user);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await page.waitForURL("/");
  return { username, base: `/a/${username}@${server.host}` };
}

const button = (page: Page, name: string) =>
  page.getByRole("main").getByRole("button", { name, exact: true });
const parts = (page: Page) =>
  page.getByRole("navigation", { name: "This user" });

test("following from a note, and unfollowing", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const { username, base } = await start(page, server);
  const by = `${username}friend`;
  await server.addUsers({
    username: by,
    more: {
      name: "A friend",
      description: "**Hello** https://friend.example",
      bannerUrl: `${server.url}/media/avatar.svg`,
      fields: [{ name: "site", value: "https://friend.example/me" }],
    },
  });
  // Other tests share the server, and look at all of a timeline.
  const mine = { by, onlyFor: username };
  const ids = await server.addNotes(
    { ...mine, text: "one" },
    { ...mine, text: "two" },
  );
  await server.addNotes({ ...mine, text: "a reply", replyId: ids[0] ?? "" });

  await page.goto(`${base}/notes/${ids[0]}`);
  await page.locator(".thread-note a.name").click();
  await expect(page).toHaveTitle(`${username}@${server.host}: @${by} - mikao`);
  await expect(page.locator("h1")).toHaveText("A friend");
  await expect(page.locator(".profile b")).toHaveText("Hello");
  await expect
    .poll(() =>
      page
        .locator(".banner")
        .evaluate((image: HTMLImageElement) => image.naturalWidth),
    )
    .toBeGreaterThan(0);
  const notes = page.locator(".notes > li");
  await expect(notes).toHaveCount(2);

  await button(page, "Follow").click();
  await expect(page.getByRole("main")).toContainText(
    "This account follows them.",
  );
  await expect(parts(page)).toContainText("Followers (1)");
  await expect(notes).toHaveCount(2);
  // The page was not only told so.
  await page.reload();
  await expect(button(page, "Unfollow")).toBeEnabled();

  await parts(page).getByRole("link", { name: "Followers" }).click();
  await expect(page.locator(".user-item")).toHaveCount(1);
  await expect(page.locator(".user-item")).toContainText(`@${username}`);
  const profile = page.url();
  await page.locator(".user-item .avatar").click();
  await expect(page).not.toHaveURL(profile);
  await expect(page.locator(".profile")).toContainText(`@${username}`);
  await page.goBack();
  await page.goBack();

  await button(page, "Unfollow").click();
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(button(page, "Unfollow")).toBeVisible();
  await button(page, "Unfollow").click();
  await page
    .getByRole("alertdialog")
    .getByText("Unfollow", { exact: true })
    .click();
  await expect(button(page, "Follow")).toBeVisible();

  await parts(page).getByRole("link", { name: "With replies" }).click();
  await expect(notes).toHaveCount(3);
  await expect(notes.first()).toContainText("a reply");
  expect(serious(problems)).toEqual([]);
});

test("asking a locked user, and the limit of the server", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const { username, base } = await start(page, server);
  const shy = `${username}shy`;
  await server.addUsers({ username: shy, locked: true });
  await page.goto(`${base}/users/${shy}`);
  await button(page, "Ask to follow").click();
  await expect(page.getByRole("main")).toContainText("not answered yet");
  await button(page, "Cancel request").click();
  await expect(button(page, "Ask to follow")).toBeVisible();
  const refused = { code: "RATE_LIMIT_EXCEEDED", retryAfter: 1790 };
  try {
    await server.fail("following/create", { status: 429, ...refused });
    await button(page, "Ask to follow").click();
    await expect(page.getByRole("main").getByRole("alert")).toContainText(
      "try again in 30 minutes",
    );
  } finally {
    await server.fail("following/create");
  }
  expect(serious(problems)).toEqual([]);
});

test("a hidden list", async ({ page, misskeys: [server], problems }) => {
  const { username, base } = await start(page, server);
  const shy = `${username}shy`;
  await server.addUsers({
    username: shy,
    more: { followersVisibility: "private" },
  });
  await server.addFollow(username, shy);
  await server.addFollow(shy, username);
  await page.goto(`${base}/users/${shy}`);
  await parts(page).getByRole("link", { name: "Followers (hidden)" }).click();
  await expect(page.getByRole("main")).toContainText(
    "This user does not let the account see this list.",
  );
  await parts(page).getByRole("link", { name: "Following (1)" }).click();
  await expect(page.locator(".user-item")).toContainText(`@${username}`);
  expect(serious(problems)).toEqual([]);
});

test("answering requests to follow, and a long list of followers", async ({
  page,
  misskeys: [server],
  problems,
}) => {
  const { username, base } = await start(page, server);
  for (let i = 1; i <= 35; i++) {
    await server.addFollow(`${username}f${i}`, username);
  }
  await server.addFollow(`${username}yes`, username, true);
  await server.addFollow(`${username}no`, username, true);
  await page.goto(`${base}/home`);
  await page.getByRole("link", { name: "Profile", exact: true }).click();
  await page.getByText("Somebody asks to follow this account").click();
  const users = page.locator(".user-item");
  await expect(users).toHaveCount(2);
  await users.nth(1).getByRole("button", { name: "Accept" }).click();
  await expect(users.nth(1)).toContainText("They follow this account now.");
  await users.nth(0).getByRole("button", { name: "Reject" }).click();
  await page
    .getByRole("alertdialog")
    .getByText("Reject", { exact: true })
    .click();
  await expect(users.nth(0)).toContainText("was rejected");
  await page.reload();
  await expect(page.getByRole("main")).toContainText("Nobody asks");

  await page.getByRole("link", { name: "Profile", exact: true }).click();
  await parts(page).getByRole("link", { name: "Followers (36)" }).click();
  await expect(users).toHaveCount(30);
  await expect(users.first()).toContainText(`@${username}yes`);
  await page.getByRole("link", { name: "Show more" }).click();
  await expect(users).toHaveCount(36);
  // All of it is there again after going back.
  await users.last().getByRole("link").click();
  await expect(page.locator("h1")).toHaveText(`seen by ${username}`);
  await expect(users).toHaveCount(0);
  await page.goBack();
  await expect(users).toHaveCount(36);
  expect(serious(problems)).toEqual([]);
});
