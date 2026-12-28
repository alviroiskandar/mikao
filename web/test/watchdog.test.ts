import { spawn } from "node:child_process";
import { once } from "node:events";
import { build } from "vite";
import { beforeAll, expect, test } from "vitest";

let watchdog: string;

beforeAll(async () => {
  const result = await build({
    configFile: false,
    logLevel: "silent",
    build: { ssr: "src/renderer/watchdog.ts", write: false },
  });
  if (!("output" in result)) throw new Error("expected one build");
  watchdog = result.output[0].code;
});

/** Runs code beside a watchdog that waits for half a second. */
async function run(code: string) {
  const script = `${watchdog}\nstartWatchdog(50, 10);\n${code}`;
  const args = ["--input-type=module", "--eval", script];
  const child = spawn(process.execPath, args, { timeout: 20_000 });
  let printed = "";
  child.stdout.on("data", (data) => {
    printed += data;
  });
  child.stderr.on("data", (data) => {
    printed += data;
  });
  const [status, signal] = await once(child, "close");
  return { status, signal, printed };
}

test("ends a process that is stuck", async () => {
  // A handler for a signal, like that of the renderer, changes nothing.
  const { signal, printed } = await run(
    'process.once("SIGTERM", () => {}); setTimeout(() => { for (;;); }, 100);',
  );
  expect(signal).toBe("SIGKILL");
  expect(JSON.parse(printed)).toMatchObject({ level: "error" });
});

test("leaves a process alone that works or ends", async () => {
  // Several times as long as the watchdog waits, with pauses.
  const { status, signal, printed } = await run(`
    for (let i = 0; i < 8; i++) {
      const end = Date.now() + 150;
      while (Date.now() < end);
      await new Promise((done) => setTimeout(done, 60));
    }`);
  expect({ status, signal, printed }).toEqual({
    status: 0,
    signal: null,
    printed: "",
  });
});
