import { randomUUID } from "node:crypto";
import { lookup } from "node:dns/promises";
import { readFileSync } from "node:fs";

import { type BrowserContext, expect, type Page } from "@playwright/test";

import { arrange, column } from "./arrange";
import { addUser, connect } from "./servers";
import { test } from "./test";

// "make test-misskey-web" runs this against the local Misskey instances.

interface Instance {
  name: string;
  url: string;
  admin: { nativeToken: string };
}

const file = process.env.MIKAO_MISSKEY_CREDENTIALS;
/** Those to test, or all. */
const names = (process.env.MIKAO_MISSKEY_INSTANCES ?? "").split(" ");
const instances: Instance[] = (
  file ? JSON.parse(readFileSync(file, "utf8")).instances : []
).filter(({ name }: Instance) => names[0] === "" || names.includes(name));

// Chromium takes every name below localhost for its own machine.
const addresses = await Promise.all(
  instances.map(async ({ url }) => {
    const { hostname } = new URL(url);
    const { address } = await lookup(hostname, 4);
    return `MAP ${hostname} ${address}`;
  }),
);
// The pages of some servers load styles, pictures and scripts from elsewhere.
// A test asks nobody outside of this host.
const rules = [...addresses, "MAP * ~NOTFOUND", "EXCLUDE 127.0.0.1"];

test.use({
  origin: "",
  misskeyHosts: instances.map(({ url }) => new URL(url).host),
  launchOptions: { args: [`--host-resolver-rules=${rules.join()}`] },
});
test.setTimeout(60_000 * Math.max(2, instances.length));

/** A picture of one pixel. */
const dot =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

/**
 * The photos of mentions are asked for with https, which these servers do not
 * speak. All others that mikao connects do.
 */
const withoutPhotos = (problems: string[]) =>
  problems.filter((text) => !text.includes("net::ERR_SSL_PROTOCOL_ERROR"));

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

/** Whether an access token can revoke itself on the server. */
async function revokesKeys(at: Instance): Promise<boolean> {
  const response = await fetch(`${at.url}/api/i/revoke-token`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: "{}",
  });
  return !(await response.text()).includes("ACCESS_DENIED");
}

/** Whether a note can stay on the server. */
async function keepsNotes(at: Instance): Promise<boolean> {
  const { params } = await call(at, at.admin.nativeToken, "endpoint", {
    endpoint: "notes/create",
  });
  return params.some(({ name }: { name: string }) => name === "localOnly");
}

/**
 * Answers for everybody outside of this host. A page that imports a script
 * from there does not start without one; what it does is of no use here.
 */
async function standInForOthers(context: BrowserContext) {
  const isLocal = ({ hostname }: URL) =>
    hostname === "127.0.0.1" || hostname.endsWith("localhost");
  await context.route(
    (url) => url.protocol.startsWith("http") && !isLocal(url),
    (route) =>
      route.request().resourceType() === "script"
        ? route.fulfill({
            contentType: "text/javascript",
            headers: { "Access-Control-Allow-Origin": "*" },
            body: 'export const detect = () => "";',
          })
        : route.abort(),
  );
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
      if (location.origin !== origin) return;
      localStorage.setItem("account", value);
      localStorage.setItem("lang", "en-US"); // Not all ask the browser.
    },
    [new URL(at.url).origin, JSON.stringify(stored)] as const,
  );
  return account;
}

/** Servers have one or the other operation for this. */
async function removeAccount(at: Instance, userId: string) {
  const token = at.admin.nativeToken;
  await call(at, token, "admin/delete-account", { userId }).catch(() =>
    call(at, token, "admin/accounts/delete", { userId }),
  );
}

test("approval on real servers, reading and writing with an account of each", async ({
  page,
  context,
  problems,
}) => {
  expect(instances.length).toBeGreaterThan(0);
  await standInForOthers(context);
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
      await page.getByLabel(/^Server/).fill(at.url);
      await page
        .getByRole("button", { name: "Continue on the server" })
        .click();
      if (!(await revokesKeys(at))) {
        const question = page.getByRole("alertdialog");
        await expect(question).toContainText("stays valid until you delete it");
        await question
          .getByRole("button", { name: "Continue on the server" })
          .click();
      }

      await page.getByText(`@${account.username}`).first().click();
      await page.getByRole("button", { name: "Continue" }).click();
      await page.getByRole("button", { name: "Accept" }).click();

      await page.getByRole("button", { name: "Connect the account" }).click();
      const address = `${account.username}@${new URL(at.url).host}`;
      await expect(page.locator("h1")).toHaveText(`${address} is connected`);
      // It got every permission that mikao asked for.
      await expect(page.getByRole("main")).not.toContainText("does not allow");
    }

    problems.length = 0; // Until here, they are of Misskey's own pages.
    // One for each. If there is only one server, the second tab shows that
    // nothing appears where nobody asked for it.
    const tabs = [page, await context.newPage()];
    while (tabs.length < made.length) tabs.push(await context.newPage());
    const addresses = made.map(
      ([at, { username }]) => `${username}@${new URL(at.url).host}`,
    );
    const used = tabs.slice(0, made.length);
    for (const [i, tab] of used.entries()) {
      await tab.goto(`/a/${addresses[i]}/home`);
    }
    for (const [i, tab] of used.entries()) {
      await tab.reload();
      await expect(tab).toHaveTitle(`${addresses[i]}: Home - mikao`);
      await expect(tab.getByRole("main")).toContainText("no notes yet");
    }

    for (const [i, [at, { token }]] of made.entries()) {
      const post = async (body: object): Promise<string> =>
        (await call(at, token, "notes/create", body)).createdNote.id;
      let id = "";
      for (let n = 1; n <= 32; n++) {
        id = await post({ text: `Note ${n} on ${at.name}.` });
      }
      await post({ text: "A reply.", replyId: id });
      await call(at, token, "notes/reactions/create", {
        noteId: id,
        reaction: "\u{1f44d}",
      });

      const tab = tabs[i] as Page;
      const notes = tab.locator(".notes > li");
      // Misskey puts notes into timelines after it has answered.
      await expect(async () => {
        await tab.reload();
        await expect(notes.first()).toContainText("A reply.", { timeout: 500 });
        await expect(notes).toHaveCount(30, { timeout: 500 });
      }).toPass();
      await tab.getByRole("link", { name: "Show older notes" }).click();
      await expect(notes).toHaveCount(33);
      // The reply shows the note it replies to.
      await expect(notes.filter({ hasText: `on ${at.name}.` })).toHaveCount(33);
      const avatar = notes.first().locator("img.avatar").first();
      await expect
        .poll(() =>
          avatar.evaluate((image: HTMLImageElement) => image.naturalWidth),
        )
        .toBeGreaterThan(0);

      await notes.nth(1).locator("a:has(time)").click();
      await expect(tab.locator(".thread-note")).toContainText("Note 32 on");
      await expect(
        tab.locator(".thread-note").getByRole("button", { pressed: true }),
      ).toContainText("1");
      await expect(notes).toContainText(["A reply."]);
      await tab.goBack();
      await expect(notes).toHaveCount(33);
      for (const name of ["Local", "Social", "Global"]) {
        await tab.getByRole("link", { name, exact: true }).click();
        await expect(tab).toHaveTitle(`${addresses[i]}: ${name} - mikao`);
        // Other tests may post at the same time.
        await expect(notes.first()).toBeVisible();
      }

      await tab.getByRole("link", { name: "Write" }).click();
      const text = `Written with mikao on ${at.name}.`;
      await tab.getByLabel("Text", { exact: true }).fill(text);
      await expect(tab.getByLabel("Only on this server")).toHaveCount(
        (await keepsNotes(at)) ? 1 : 0,
      );
      await tab.getByLabel("Attach files").setInputFiles({
        name: "dot.png",
        mimeType: "image/png",
        buffer: Buffer.from(dot, "base64"),
      });
      await tab.getByLabel("Description").fill("A dot");
      await tab
        .getByRole("button", { name: `Post as ${addresses[i]}` })
        .click();
      await tab.getByRole("link", { name: "Show it" }).click();
      const written = tab.locator(".thread-note");
      await expect(written).toContainText(text);
      await expect
        .poll(() =>
          written
            .getByRole("img", { name: "A dot" })
            .evaluate((image: HTMLImageElement) => image.naturalWidth),
        )
        .toBe(1);
      await written.getByRole("button", { name: "React", exact: true }).click();
      await tab.getByLabel("Search").fill("tada");
      await tab.getByRole("button", { name: /tada/ }).click();
      await expect(
        written.getByRole("button", { name: "🎉 1", pressed: true }),
      ).toBeVisible();

      // A reply with a poll, a vote in it, and its end.
      await written.getByRole("button", { name: "Reply" }).click();
      await tab.getByLabel("Text", { exact: true }).fill("Which one?");
      await tab.getByLabel("Poll").check();
      await tab.getByLabel("Choice 1").fill("This");
      await tab.getByLabel("Choice 2").fill("That");
      await tab
        .getByRole("button", { name: `Post as ${addresses[i]}` })
        .click();
      await tab.getByRole("link", { name: "Show it" }).click();
      await expect(written).toContainText("Which one?");
      await written.getByRole("button", { name: "Vote for That" }).click();
      const dialog = tab.getByRole("alertdialog");
      await dialog.getByRole("button", { name: "Vote" }).click();
      await expect(written).toContainText("That (your vote)");
      await written.locator(".more-menu summary").click();
      await written.getByRole("button", { name: "Delete" }).click();
      await dialog.getByRole("button", { name: "Delete" }).click();
      await expect(tab.getByRole("main")).toContainText("deleted");

      // The minute that has begun, by the clocks of the browser.
      const now = await tab.evaluate(() => {
        const at = new Date();
        at.setMinutes(at.getMinutes() - at.getTimezoneOffset());
        return at.toISOString().slice(0, 16);
      });
      await tab.getByRole("link", { name: "Write" }).click();
      await tab.getByLabel("Text", { exact: true }).fill(`Later. ${text}`);
      await tab.getByLabel("Post it later").check();
      await tab.getByLabel("Time", { exact: true }).fill(now);
      await tab
        .getByRole("button", { name: `Schedule as ${addresses[i]}` })
        .click();
      await tab.getByRole("link", { name: "Show all scheduled posts" }).click();
      await tab
        .getByRole("link", { name: "Show the note" })
        .click({ timeout: 45_000 });
      await expect(written).toContainText(`Later. ${text}`);
    }

    // Each tab hears of its own account only, without being loaded again.
    for (const [i, tab] of used.entries()) {
      await tab.goto(`/a/${addresses[i]}/home`);
      await expect(tab.getByRole("main")).toContainText("appear by themselves");
    }
    for (const [i, [at, { token }]] of made.entries()) {
      const { createdNote } = await call(at, token, "notes/create", {
        text: `Live on ${at.name}.`,
      });
      const tab = tabs[i] as Page;
      const first = tab.locator(".notes > li").first();
      await expect(first).toContainText(`Live on ${at.name}.`);
      // Nothing tells when Misskey watches the note.
      await tab.waitForTimeout(1_000);
      await call(at, token, "notes/delete", { noteId: createdNote.id });
      await expect(first).toContainText("It was deleted.");
      await expect(
        (tabs[(i + 1) % tabs.length] as Page).getByText(`Live on ${at.name}.`),
      ).toHaveCount(0);
    }
    expect(withoutPhotos(problems)).toEqual([]);
  } finally {
    for (const [at, { id }] of made) await removeAccount(at, id);
  }
});

for (const at of instances) {
  test(`columns of two accounts on a real server: ${at.name}`, async ({
    page,
    context,
    problems,
  }) => {
    const user = addUser(password);
    const made: Account[] = [];
    try {
      for (let i = 0; i < 2; i++) {
        const account = await addAccount(at, context);
        made.push(account);
        const { token } = await call(at, account.token, "miauth/gen-token", {
          session: null,
          name: "mikao test",
          permission: [
            "read:account",
            "read:notifications",
            "write:notes",
            "write:reactions",
          ],
        });
        connect(user, at.url, token);
      }
      const [first, second] = made as [Account, Account];
      await page.goto("/login");
      await page.getByLabel("Name").fill(user);
      await page.getByLabel("Password").fill(password);
      await page
        .getByRole("main")
        .getByRole("button", { name: "Log in" })
        .click();
      await page.waitForURL("/");
      await arrange(page, "a:0:local", "b:1:local");
      await page.setViewportSize({ width: 1000, height: 800 });
      await page.goto("/columns");
      for (const id of ["a", "b"]) {
        await expect(column(page, id)).toContainText("appear by themselves");
      }

      // It comes to both columns by itself, each through its own stream.
      const text = `For two columns ${randomUUID()}.`;
      const { createdNote } = await call(at, first.token, "notes/create", {
        text,
      });
      const noteIn = (id: string) =>
        column(page, id).locator("[data-anchor]").filter({ hasText: text });
      await expect(noteIn("a")).toBeVisible();
      const note = noteIn("b");
      await expect(note).toBeVisible();
      await note.getByRole("button", { name: "React", exact: true }).click();
      await page.getByLabel("Search").fill("tada");
      await page.getByRole("button", { name: /tada/ }).click();
      await expect(
        note.getByRole("button", { name: "🎉 1", pressed: true }),
      ).toBeVisible();

      const reactions = await call(at, first.token, "notes/reactions", {
        noteId: createdNote.id,
      });
      expect(
        reactions.map(({ user }: { user: { id: string } }) => user.id),
      ).toEqual([second.id]);
      // The other column hears of it, and that its account has not done it.
      await expect(
        noteIn("a").getByRole("button", { name: "🎉 1" }),
      ).toBeVisible();
      await expect(
        noteIn("a").getByRole("button", { name: "🎉 1", pressed: true }),
      ).toHaveCount(0);
      expect(withoutPhotos(problems)).toEqual([]);
    } finally {
      for (const { id } of made) await removeAccount(at, id);
    }
  });
}
