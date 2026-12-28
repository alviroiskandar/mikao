import { defineConfig } from "@playwright/test";

import type { Options } from "./e2e/test";

export default defineConfig<object, Options>({
  testDir: "e2e",
  // Needs real servers.
  testIgnore: [
    ...(process.env.MIKAO_MISSKEY_CREDENTIALS ? [] : ["misskey.spec.ts"]),
    ...(process.env.MIKAO_MASTODON_STATE ? [] : ["mastodon.spec.ts"]),
  ],
  outputDir: "test-results",
  // Generous, for hosts that are busy with other work.
  timeout: 60_000,
  expect: { timeout: 15_000 },
  forbidOnly: true,
  workers: 4,
  reporter: "list",
  use: { trace: "retain-on-failure" },
  projects: [
    { name: "with renderer", use: { rendered: true } },
    { name: "without renderer", use: { rendered: false } },
  ],
});
