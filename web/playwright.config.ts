import { defineConfig } from "@playwright/test";

import type { Options } from "./e2e/test";

export default defineConfig<object, Options>({
  testDir: "e2e",
  globalSetup: "./e2e/setup.ts",
  outputDir: "test-results",
  timeout: 20_000,
  forbidOnly: true,
  workers: 2,
  reporter: "list",
  use: { trace: "retain-on-failure" },
  projects: [
    { name: "with renderer", use: { rendered: true } },
    { name: "without renderer", use: { rendered: false } },
  ],
});
