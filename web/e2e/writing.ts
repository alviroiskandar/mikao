import type { Page } from "@playwright/test";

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
