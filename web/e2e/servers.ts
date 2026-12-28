import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { createInterface } from "node:readline";

/** A process that logs JSON, "listening" among it. */
class Server {
  private constructor(
    private process: ChildProcess,
    readonly port: number,
  ) {}

  static async start(command: string[], env: Record<string, string>) {
    const [file = "", ...args] = command;
    const child = spawn(file, args, {
      env: { ...process.env, ...env },
      stdio: ["ignore", "pipe", "pipe"],
    });
    const port = await new Promise<number>((resolve, reject) => {
      child.once("error", reject);
      child.once("exit", (code) =>
        reject(new Error(`${file} exited: ${code}`)),
      );
      for (const output of [child.stdout, child.stderr]) {
        createInterface(output).on("line", (line) => {
          console.log(line);
          const entry = JSON.parse(line);
          if (entry.msg !== "listening") return;
          resolve(entry.port ?? Number(entry.address.split(":").at(-1)));
        });
      }
    });
    return new Server(child, port);
  }

  async stop() {
    if (this.process.exitCode !== null) return;
    const exited = new Promise((done) => this.process.once("exit", done));
    this.process.kill();
    await exited;
  }
}

export const startRenderer = () =>
  Server.start(["node", "dist-renderer/renderer.js"], { RENDERER_PORT: "0" });

/** Shows the samples of notes, for which "npm run build-samples" is needed. */
export const startSamples = () =>
  Server.start(["node", "dist-samples/server/samples.js"], {});

// scripts/with-test-servers.sh sets the variables.
const database = {
  MIKAO_DATABASE_URL: process.env.MIKAO_TEST_DATABASE_URL ?? "",
  MIKAO_DATABASE_PASSWORD: process.env.MIKAO_TEST_DATABASE_PASSWORD ?? "",
};

/** Creates the schema, once for all of a run's servers. */
export function migrate() {
  execFileSync("../bin/mikao", ["migrate"], {
    env: { ...process.env, ...database },
    stdio: "inherit",
  });
}

export const startMikao = (rendererPort: number) =>
  Server.start(["../bin/mikao", "serve"], {
    ...database,
    MIKAO_LISTEN: "127.0.0.1:0",
    MIKAO_ORIGIN: "https://mikao.example",
    MIKAO_RENDERER_URL: `http://127.0.0.1:${rendererPort}`,
  });
