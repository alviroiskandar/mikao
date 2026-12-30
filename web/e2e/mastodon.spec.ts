import { lookup } from "node:dns/promises";
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { type Browser, expect, type Page } from "@playwright/test";

import { arrange, column } from "./arrange";
import { addUser } from "./servers";
import { test } from "./test";
import { attachCropped, croppedSize } from "./writing";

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
  // Streams can be on a host of their own; deploy/mastodon/compose.yaml.
  misskeyHosts: instances.flatMap(({ name, url }) => {
    const { host, port } = new URL(url);
    return [host, `streaming-${name}.localhost:${port}`];
  }),
  launchOptions: { args: [`--host-resolver-rules=${addresses.join()}`] },
  // The certificates are of the instances' own authority.
  ignoreHTTPSErrors: true,
  actionTimeout: 15_000,
});
test.setTimeout(240_000);

const password = "correct horse battery staple";
const back = "/settings/connections/miauth";

test("accounts on real Mastodon servers are connected, read and removed", async ({
  page,
  browser,
  problems,
}) => {
  expect(instances.length).toBeGreaterThan(0);
  await logIn(page);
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
      notifications: { last_read_id: "1" },
    });
    const begin = async () => {
      await page.getByLabel(/^Server/).fill(url);
      await page
        .getByRole("button", { name: "Continue on the server" })
        .click();
    };
    await begin();
    await logInThere(page, "alice");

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
  expect(problems.filter((text) => !text.includes("mastodon"))).toEqual([]);
});

/** Logs a new user in to mikao, on the page of the connections. */
async function logIn(page: Page) {
  await page.goto("/login?next=/settings/connections");
  await page.getByLabel("Name").fill(addUser(password));
  await page.getByLabel("Password").fill(password);
  await page.getByRole("main").getByRole("button", { name: "Log in" }).click();
  await expect(page).toHaveTitle("Connections - mikao");
}

/** Logs in to the page of an instance. */
async function logInThere(page: Page, username: string) {
  await page.locator("[name='user[email]']").fill(`${username}@example.com`);
  await page.locator("[name='user[password]']").fill(read("password").trim());
  await page.getByRole("button", { name: "Log in" }).click();
}

for (const instance of instances) {
  test(`an account on a real Mastodon server writes: ${instance.name}`, async ({
    page,
  }) => {
    const { url } = instance;
    const address = `carol@${new URL(url).host}`;
    await logIn(page);
    await connectThere(page, instance, "carol");

    const mark = `mark${Date.now()}`;
    const { id: theirs } = await act<{ id: string }>(
      page,
      instance,
      "dave",
      "POST",
      "/api/v1/statuses",
      {
        status: `Which ones? ${mark}`,
        visibility: "public",
        poll: {
          options: ["Tea", "Coffee", "Water"],
          multiple: true,
          expires_in: 3600,
        },
      },
    );
    try {
      await writeNew(page, address, mark);
      await answer(page, address, theirs, mark);
      await later(page, address, mark);
      await hear(page, address, instance, mark);
    } finally {
      await act(page, instance, "dave", "DELETE", `/api/v1/statuses/${theirs}`);
    }
  });
}

/** Connects an account, from the page of the connections. */
async function connectThere(page: Page, { url }: Instance, username: string) {
  await page.getByLabel(/^Server/).fill(url);
  await page.getByRole("button", { name: "Continue on the server" }).click();
  await logInThere(page, username);
  await page.getByRole("button", { name: "Authorize" }).click();
  await page.getByRole("button", { name: "Connect the account" }).click();
  await expect(page.locator("h1")).toHaveText(
    `${username}@${new URL(url).host} is connected`,
  );
}

for (const instance of instances) {
  test(`columns of two accounts on a real Mastodon server: ${instance.name}`, async ({
    page,
    context,
    problems,
  }) => {
    const { hostname } = new URL(instance.url);
    await logIn(page);
    await connectThere(page, instance, "carol");
    // The server would approve carol again otherwise.
    await context.clearCookies({ domain: hostname });
    await page.goto("/settings/connections");
    await connectThere(page, instance, "dave");
    await arrange(page, "a:0:local", "b:1:local");
    await page.setViewportSize({ width: 1000, height: 800 });
    await page.goto("/columns");
    for (const id of ["a", "b"]) {
      await expect(column(page, id)).toContainText("appear by themselves");
    }

    // It comes to both columns by itself, each through its own stream.
    const text = `For two columns ${Date.now()}`;
    const { id } = await act<{ id: string }>(
      page,
      instance,
      "bob",
      "POST",
      "/api/v1/statuses",
      { status: text, visibility: "public" },
    );
    try {
      const postIn = (id: string) =>
        column(page, id).locator("[data-anchor]").filter({ hasText: text });
      await expect(postIn("a")).toBeVisible();
      await postIn("b")
        .getByRole("button", { name: "Favorite", exact: true })
        .click();
      await expect(
        postIn("b").getByRole("button", { name: "Remove Favorite" }),
      ).toBeVisible();
      const by = async () => {
        const path = `/api/v1/statuses/${id}/favourited_by`;
        const users = await act<{ username: string }[]>(
          page,
          instance,
          "bob",
          "GET",
          path,
        );
        return users.map(({ username }) => username);
      };
      await expect.poll(by).toEqual(["dave"]);

      // The account of the other column has not done it, also once that column
      // has asked again.
      await column(page, "a")
        .getByRole("link", { name: "Look for posts" })
        .click();
      await expect(postIn("a").locator(".note-actions")).toContainText("1");
      await expect(
        postIn("a").getByRole("button", { name: "Favorite", exact: true }),
      ).toBeVisible();
      expect(problems.filter((text) => !text.includes("mastodon"))).toEqual([]);
    } finally {
      await act(page, instance, "bob", "DELETE", `/api/v1/statuses/${id}`);
    }
  });
}

const textOf = (page: Page) => page.getByLabel("Text", { exact: true });

/** Answers the question that a button asks. */
const confirm = (page: Page, name: string) =>
  page.getByRole("alertdialog").getByRole("button", { name }).click();

async function attach(page: Page) {
  await page.getByLabel("Attach files").setInputFiles({
    name: "dot.png",
    mimeType: "image/png",
    buffer: Buffer.from(
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==",
      "base64",
    ),
  });
  await expect(page.getByText("+ ALT")).toBeVisible();
}

async function writeNew(page: Page, address: string, mark: string) {
  const main = page.getByRole("main");
  await page.goto(`/a/${address}/compose`);
  await expect(page.locator("h1")).toHaveText("New post");
  await expect(main).toContainText("Its language is given as English");
  await textOf(page).fill(`A dot ${mark}`);
  await attachCropped(page, "dot.png", "One dot");
  await page.getByLabel("The files are sensitive").check();
  await page.getByLabel("Who can see it").selectOption("home");
  await page.getByRole("button", { name: `Post as ${address}` }).click();
  await expect(main).toContainText(`Posted as ${address}.`);
  await main.getByRole("link", { name: "Show it" }).click();
  const made = page.locator(".thread-note");
  await expect(made).toContainText(`A dot ${mark}`);
  await expect(made).toContainText("Quiet public");
  await made.getByRole("button", { name: "Sensitive image" }).click();
  const image = page.getByRole("img", { name: "One dot" });
  await expect(image).toBeVisible();
  await expect
    .poll(() => image.evaluate((image: HTMLImageElement) => image.naturalWidth))
    .toBe(croppedSize);
  await made.locator(".note-actions summary").click();
  await made.getByRole("button", { name: "Delete" }).click();
  await confirm(page, "Delete");
  await expect(made).not.toContainText("A dot");

  // A private mention goes to nobody but those who are chosen.
  await page.goto(`/a/${address}/compose`);
  await textOf(page).fill(`Not you, @bob ${mark}`);
  await page.getByLabel("Who can see it").selectOption("specified");
  await page.getByLabel("Add a user").fill("@dave");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await expect(main).toContainText(
    "It goes to these users and to nobody else.",
  );
  await expect(main.locator(".recipients")).toContainText("@dave");
  await expect(main).toContainText(
    "The post also names @bob, who is not among",
  );
  await page.getByRole("button", { name: `Post as ${address}` }).click();
  await expect(page.getByRole("alert")).toContainText("names @bob, who would");
}

async function answer(page: Page, address: string, id: string, mark: string) {
  const main = page.getByRole("main");
  await page.goto(`/a/${address}/notes/${id}`);
  const question = page.locator(".thread-note");
  await question.getByLabel("Choose Tea").check();
  await question.getByLabel("Choose Water").check();
  await question.getByRole("button", { name: "Vote" }).click();
  await expect(page.getByRole("alertdialog")).toContainText("only once");
  await confirm(page, "Vote");
  await expect(question.getByRole("button", { name: "Vote" })).toHaveCount(0);

  await question.getByRole("button", { name: "Favorite", exact: true }).click();
  await question.getByRole("button", { name: "Remove Favorite" }).click();
  await question.getByRole("button", { name: "Boost" }).click();
  await confirm(page, "Boost");
  await expect(main).toContainText(`Boosted as ${address}.`);
  // Now only the server knows of the boost.
  await page.reload();
  await question.getByRole("button", { name: "Take back the boost" }).click();
  await expect(main).toContainText("The boost is taken back.");
  await expect(question.getByRole("button", { name: "Boost" })).toBeVisible();

  await question.getByRole("button", { name: "Reply", exact: true }).click();
  await expect(textOf(page)).toHaveValue("@dave ");
  await textOf(page).fill(`All of them ${mark}`);
  await expect(main).toContainText("@dave will not be told of this reply");
  await textOf(page).fill(`@dave All of them ${mark}`);
  await page.getByRole("button", { name: `Post as ${address}` }).click();
  await expect(main).toContainText(`Posted as ${address}.`);
  await page.reload();
  await expect(main).toContainText(`@dave All of them ${mark}`);
}

/** What others do shows on pages that are open. */
async function hear(
  page: Page,
  address: string,
  instance: Instance,
  mark: string,
) {
  const main = page.getByRole("main");
  const say = (who: string, status: string) =>
    act<{ id: string }>(page, instance, who, "POST", "/api/v1/statuses", {
      status,
      visibility: "public",
    });
  await page.goto(`/a/${address}/home`);
  await expect(main.locator(".live")).toContainText("New posts appear");
  const mine = await say("carol", `By another program ${mark}`);
  await expect(main).toContainText(`By another program ${mark}`);
  await act(page, instance, "carol", "PUT", `/api/v1/statuses/${mine.id}`, {
    status: `Changed there ${mark}`,
  });
  // The server tells at once, but not of a post that is not in the timeline yet
  // which it still puts together. mikao looks once a minute.
  const looked = { timeout: 75_000 };
  await expect(main).toContainText(`Changed there ${mark}`, looked);
  await act(page, instance, "carol", "DELETE", `/api/v1/statuses/${mine.id}`);
  await expect(main).not.toContainText(`Changed there ${mark}`, looked);

  await page
    .getByRole("navigation", { name: "This account" })
    .getByRole("link", { name: /^Notifications/ })
    .click();
  await expect(main.locator(".live")).toBeVisible();
  const theirs = await say("dave", `@carol are you there? ${mark}`);
  await expect(main).toContainText(`are you there? ${mark}`);
  await act(page, instance, "dave", "DELETE", `/api/v1/statuses/${theirs.id}`);

  await page.goto(`/a/${address}/local`);
  await expect(main.locator(".live")).toBeVisible();
  const local = await say("dave", `Hello, everybody ${mark}`);
  await expect(main).toContainText(`Hello, everybody ${mark}`);
  await act(page, instance, "dave", "DELETE", `/api/v1/statuses/${local.id}`);
}

async function later(page: Page, address: string, mark: string) {
  const main = page.getByRole("main");
  await page.goto(`/a/${address}/compose`);
  // The private mention that was refused is still a draft.
  await textOf(page).fill(`Tomorrow ${mark}`);
  await attach(page);
  await page.getByText("Post it later").click();
  await expect(main).toContainText("The latest possible time is");
  await page.getByRole("button", { name: `Schedule as ${address}` }).click();
  await expect(main).toContainText(/scheduled/i);
  await page.goto(`/a/${address}/scheduled`);
  await expect(main).toContainText(`Tomorrow ${mark}`);
  await expect(main).toContainText("Private mention to @dave");
  await main.getByRole("button", { name: "Cancel" }).click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Cancel" })
    .last()
    .click();
  await expect(main).not.toContainText(`Tomorrow ${mark}`);
}

const post = (page: Page, text: string) =>
  page.locator("article").filter({ hasText: text }).first();

async function readAccount(page: Page, address: string) {
  const main = page.getByRole("main");
  await page.goto(`/a/${address}/home`);
  await expect(main).toContainText("Hello from alice!");
  await expect(
    page.getByRole("navigation", { name: "This account" }),
  ).toHaveText(/^TimelinesNotifications.*Scheduled *Profile *Write$/);
  for (const name of ["Renote", "Like", "React", "Follow"]) {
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
}

/** Has a user of the instance do something without mikao. */
async function act<Answer = unknown>(
  page: Page,
  { url, users }: Instance,
  who: string,
  method: string,
  path: string,
  data: Record<string, unknown> = {},
): Promise<Answer> {
  const token = users.find(({ username }) => username === who)?.token;
  const headers = { Authorization: `Bearer ${token}` };
  const answer = await page.request.fetch(url + path, {
    method,
    headers,
    data,
  });
  expect(answer.status(), `${method} ${path}`).toBe(200);
  return answer.json();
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
  await expect(main).toContainText("bob favorited your post");
  await expect(main).toContainText("bob boosted your post");
  await expect(main).toContainText("bob replied to you");
  await expect(link).not.toContainText("unread");
  // So it is for the server, too.
  await page.reload();
  await expect(main).toContainText("bob favorited your post");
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
