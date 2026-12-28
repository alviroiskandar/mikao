import { Worker } from "node:worker_threads";

// Runs in a thread of its own, since nothing else in the process gets a
// turn while the main thread is stuck. It is a string because the
// renderer's build is a single file. console.log would need the main
// thread, and so would a handler for SIGTERM.
const source = `
const { writeSync } = require("node:fs");
const { workerData } = require("node:worker_threads");
const { beats, interval, patience } = workerData;
let last = Atomics.load(beats, 0);
let missed = 0;
setInterval(() => {
  const now = Atomics.load(beats, 0);
  missed = now === last ? missed + 1 : 0;
  last = now;
  if (missed < patience) return;
  const time = new Date().toISOString();
  const msg = "stuck, so the process ends itself";
  try {
    writeSync(1, JSON.stringify({ time, level: "error", msg }) + "\\n");
  } finally {
    process.kill(process.pid, "SIGKILL");
  }
}, interval);
`;

/**
 * Kills the process once its main thread has done nothing for patience
 * times interval milliseconds, for example because a page renders without
 * end. Whoever started the process starts it again. Without this, it
 * would stay as it is: Docker only marks a container as unhealthy.
 *
 * Both threads count turns and not time, so that a process that was
 * suspended or had to wait for a CPU is not taken for a stuck one.
 */
export function startWatchdog(interval = 1000, patience = 10) {
  const beats = new Int32Array(new SharedArrayBuffer(4));
  setInterval(() => Atomics.add(beats, 0, 1), interval / 2).unref();
  const workerData = { beats, interval, patience };
  // Without the flags of the process, which may change how source is read.
  new Worker(source, { eval: true, execArgv: [], workerData }).unref();
}
