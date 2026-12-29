import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

// "vite build" makes the browser's files, "vite build --ssr <entry>" the
// renderer's single file. "--mode samples" builds the pages for looking at
// notes during development instead, which are in samples/.
export default defineConfig(({ isSsrBuild, mode }) => ({
  plugins: [react()],
  build:
    mode === "samples"
      ? {
          outDir: isSsrBuild ? "dist-samples/server" : "dist-samples/browser",
          copyPublicDir: false,
          assetsInlineLimit: 0,
          rollupOptions: {
            ...(!isSsrBuild && { input: "samples/browser.tsx" }),
            output: {
              entryFileNames: "samples.js",
              assetFileNames: ({ names }) =>
                names[0]?.endsWith(".woff2")
                  ? "[name][extname]"
                  : "samples[extname]",
            },
          },
        }
      : isSsrBuild
        ? {
            outDir: "dist-renderer",
            copyPublicDir: false,
            rollupOptions: {
              // All in one, also what browsers load only when they need it.
              output: { entryFileNames: "renderer.js", codeSplitting: false },
            },
            // Readable stack traces are all the renderer logs about errors.
            minify: false,
          }
        : {
            outDir: "dist",
            // Go finds the hashed names in dist/.vite/manifest.json.
            manifest: true,
            rollupOptions: { input: "src/browser.tsx" },
            // The content security policy has no data: URLs.
            assetsInlineLimit: 0,
          },
  // The renderer's image has no node_modules.
  ...(isSsrBuild && {
    ssr: { noExternal: true as const },
    define: { "process.env.NODE_ENV": '"production"' },
  }),
  // Tests that are stuck fail all the same, and a busy host is no reason.
  test: {
    include: ["test/**/*.test.{ts,tsx}"],
    setupFiles: "test/setup.ts",
    testTimeout: 30_000,
  },
}));
