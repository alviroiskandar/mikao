import { expect, type Page } from "@playwright/test";

import { addUser, mikao } from "./servers";
import { test } from "./test";

const password = "correct horse battery staple";

async function open(page: Page, name: string) {
  await page.goto("/login?next=/admin/settings");
  await page.getByLabel("Name").fill(name);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
}

function addSuperadmin(): string {
  const name = addUser(password);
  mikao("user", "set-role", name, "superadmin");
  return name;
}

/** The section of one setting. */
const section = (page: Page, title: string) =>
  page.locator("section").filter({
    has: page.getByRole("heading", { name: title }),
  });

test.afterEach(() => {
  mikao("settings", "reset", "allowed-servers");
  mikao("settings", "reset", "new-connections");
});

test("only superadmins see the system settings", async ({ page }) => {
  await open(page, addUser(password));
  await expect(page).toHaveTitle("Page not found - mikao");
});

test("changing settings, also from the command line", async ({
  page,
  problems,
}) => {
  await open(page, addSuperadmin());
  await expect(page).toHaveTitle("System settings - mikao");
  const servers = section(page, "Allowed servers");
  const input = servers.getByRole("textbox");
  await expect(input).toHaveValue("");
  await input.fill("B.example.com\na.example.com");
  await servers.getByRole("button", { name: "Save" }).click();
  await expect(servers.getByRole("status")).toHaveText("Saved.");
  await expect(input).toHaveValue(
    "https://a.example.com\nhttps://b.example.com",
  );

  const connections = section(page, "New connections");
  const box = connections.getByRole("checkbox");
  await box.uncheck();
  await connections.getByRole("button", { name: "Save" }).click();
  await expect(connections.getByRole("status")).toHaveText("Saved.");
  await page.reload();
  await expect(box).not.toBeChecked();

  // The server that is running has the change of a command at once.
  mikao("settings", "set", "new-connections", "true");
  await page.reload();
  await expect(box).toBeChecked();
  await expect(input).toHaveValue(
    "https://a.example.com\nhttps://b.example.com",
  );
  expect(problems).toEqual([]);
});

test("two superadmins at once", async ({ page, browser, baseURL }) => {
  const context = await browser.newContext({ baseURL: baseURL ?? "" });
  const second = await context.newPage();
  await open(page, addSuperadmin());
  await open(second, addSuperadmin());
  const mine = section(page, "Allowed servers");
  const theirs = section(second, "Allowed servers");
  await expect(mine.getByRole("textbox")).toHaveValue("");

  await theirs.getByRole("textbox").fill("theirs.example.com");
  await theirs.getByRole("button", { name: "Save" }).click();
  await expect(theirs.getByRole("status")).toHaveText("Saved.");

  await mine.getByRole("textbox").fill("mine.example.com");
  await mine.getByRole("button", { name: "Save" }).click();
  await expect(mine).toContainText("https://theirs.example.com");
  await expect(mine.getByRole("textbox")).toHaveValue("mine.example.com");
  await second.reload();
  await expect(theirs.getByRole("textbox")).toHaveValue(
    "https://theirs.example.com",
  );

  // Now that it has been seen, it can be replaced.
  await mine.getByRole("button", { name: "Save" }).click();
  await expect(mine.getByRole("status")).toHaveText("Saved.");
  await expect(mine.getByRole("textbox")).toHaveValue(
    "https://mine.example.com",
  );
  await expect(mine.getByRole("alert")).toHaveCount(0);
  await context.close();
});
