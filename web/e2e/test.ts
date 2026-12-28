import { test as base } from "@playwright/test";

import { createDatabase, startMikao, startRenderer } from "./servers";

export interface Options {
  /** Whether the renderer runs; playwright.config.ts sets it. */
  rendered: boolean;
}

type Server = Awaited<ReturnType<typeof startMikao>>;

/** Runs each test against its own mikao, with the renderer or without. */
export const test = base.extend<
  { problems: string[] },
  Options & { mikao: Server }
>({
  rendered: [true, { option: true, scope: "worker" }],
  mikao: [
    async ({ rendered }, use, { workerIndex }) => {
      createDatabase();
      const renderer = await startRenderer();
      const mikao = await startMikao(renderer.port, workerIndex);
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
