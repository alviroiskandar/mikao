import { type ChildProcess, spawn } from "node:child_process";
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

export const startMikao = (rendererPort: number) =>
  Server.start(["../bin/mikao", "serve"], {
    MIKAO_LISTEN: "127.0.0.1:0",
    MIKAO_ORIGIN: "https://mikao.example",
    MIKAO_RENDERER_URL: `http://127.0.0.1:${rendererPort}`,
  });
