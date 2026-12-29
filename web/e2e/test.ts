import { test as base, type Page } from "@playwright/test";

import {
  createDatabase,
  type Misskey,
  startMikao,
  startMisskey,
  startRenderer,
} from "./servers";

export interface Options {
  /** Whether the renderer runs; playwright.config.ts sets it. */
  rendered: boolean;
  /** MIKAO_ORIGIN; without one, mikao has to find out where it is. */
  origin: string;
  /** Hosts of Misskey servers besides those of the fixture misskeys. */
  misskeyHosts: string[];
}

type Server = Awaited<ReturnType<typeof startMikao>>;

/** Runs each test against its own mikao, with the renderer or without. */
export const test = base.extend<
  { problems: string[] },
  Options & { mikao: Server; misskeys: [Misskey, Misskey] }
>({
  rendered: [true, { option: true, scope: "worker" }],
  origin: ["https://mikao.example", { option: true, scope: "worker" }],
  misskeyHosts: [[], { option: true, scope: "worker" }],
  misskeys: [
    // biome-ignore lint/correctness/noEmptyPattern: Playwright demands it
    async ({}, use) => {
      const servers = await Promise.all([startMisskey(), startMisskey()]);
      await use(servers);
      await Promise.all(servers.map((server) => server.stop()));
    },
    { scope: "worker" },
  ],
  mikao: [
    async (
      { rendered, origin, misskeyHosts, misskeys },
      use,
      { workerIndex },
    ) => {
      createDatabase();
      const renderer = await startRenderer();
      const mikao = await startMikao(renderer.port, workerIndex, origin, [
        ...misskeys.map((server) => server.host),
        ...misskeyHosts,
      ]);
      if (!rendered) await renderer.stop();
      await use(mikao);
      await mikao.stop();
      await renderer.stop();
    },
    { scope: "worker" },
  ],
  baseURL: async ({ mikao }, use) => use(`http://127.0.0.1:${mikao.port}`),
  // Hydration errors, blocked content and everything else the browser
  // complains about.
  problems: async ({ page }, use) => {
    const problems: string[] = [];
    page.on("pageerror", (error) => problems.push(String(error)));
    page.on("console", (message) => {
      if (["error", "warning"].includes(message.type())) {
        problems.push(message.text());
      }
    });
    await use(problems);
  },
});

/** Opens what has the settings, the theme and the logout. */
export const openMenu = (page: Page) =>
  page.getByRole("button", { name: /^Menu of / }).click();
