import { type ChildProcess, execFileSync, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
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
const server = {
  MIKAO_DATABASE_URL: process.env.MIKAO_TEST_DATABASE_URL ?? "",
  MIKAO_DATABASE_PASSWORD: process.env.MIKAO_TEST_DATABASE_PASSWORD ?? "",
};

const binary = "../bin/mikao";

// Each worker has a database, since settings apply to all of a mikao.
// Playwright gives every worker process a number of its own.
const name = `e2e_${process.env.TEST_WORKER_INDEX}`;
const database = {
  ...server,
  MIKAO_DATABASE_URL: server.MIKAO_DATABASE_URL.replace(/[^/]*$/, name),
  // Commands tell the server through it what they have changed.
  MIKAO_REDIS_URL: `${process.env.MIKAO_TEST_REDIS_URL}/${Number(process.env.TEST_WORKER_INDEX) % 16}`,
  MIKAO_KEY_FILE: join(mkdtempSync(join(tmpdir(), "mikao-e2e-")), "key"),
};

/** Runs a command line of mikao, beside the server that is running. */
export function mikao(...args: string[]) {
  execFileSync(binary, args, {
    env: { ...process.env, ...database },
    stdio: ["ignore", "ignore", "inherit"],
  });
}

/** Connects an account to a user, by its access token. */
export function connect(user: string, server: string, key: string) {
  const args = ["account", "add", server, "--owner", user];
  execFileSync(binary, args, {
    env: {
      ...process.env,
      ...database,
      MIKAO_DEV_MISSKEY_HOSTS: new URL(server).host,
    },
    input: key,
    stdio: ["pipe", "ignore", "inherit"],
  });
}

/** Creates the worker's database, once. */
export function createDatabase() {
  execFileSync("../bin/createdb", [name], {
    env: { ...process.env, ...server },
    stdio: "inherit",
  });
  mikao("migrate");
  mikao("key", "create");
}

export type Role = "user" | "admin" | "superadmin";

/** Creates a user, whose name nobody else has, with this password. */
export function addUser(password: string, role: Role = "user"): string {
  const name = `u${randomUUID().slice(0, 8)}`;
  execFileSync(binary, ["user", "create", name, "--role", role], {
    env: { ...process.env, ...database },
    input: password,
    stdio: ["pipe", "ignore", "inherit"],
  });
  return name;
}

interface FakeUser {
  username: string;
  host?: string;
  locked?: boolean;
  /** Further fields of the profile, as Misskey calls them. */
  more?: Record<string, unknown>;
}

interface FakeNote {
  by: string;
  /** The server of the author, if it is another one. */
  host?: string;
  text?: string;
  cw?: string;
  onlyFor?: string;
  replyId?: string;
  renoteId?: string;
  reactions?: Record<string, number>;
  /** Users who gave some of them, the latest first. */
  reactedBy?: { by: string; host?: string; reaction: string }[];
  /** Further fields, as Misskey calls them. */
  more?: object;
}

/** What accounts have written; internal/misskeytest/fakewrites.go. */
interface Written {
  posts: {
    id: string;
    by: string;
    text: string;
    visibility: string;
    visibleUserIds: string[] | null;
    replyId: string;
    renoteId: string;
    fileIds: string[] | null;
  }[];
  files: {
    id: string;
    by: string;
    name: string;
    comment: string;
    sensitive: boolean;
    size: number;
    type: string;
  }[];
}

interface FakeNotification {
  for: string;
  type: string;
  by?: string;
  noteId?: string;
  reaction?: string;
}

/** A server that answers like Misskey; internal/misskeytest/fakeserver. */
export async function startMisskey() {
  const server = await Server.start(["../bin/fakeserver"], {});
  const host = `localhost:${server.port}`;
  const post = async (path: string, form: Record<string, string>) => {
    const body = new URLSearchParams(form);
    const url = `http://${host}/test/${path}`;
    return (await fetch(url, { method: "POST", body })).text();
  };
  return {
    host,
    url: `http://${host}`,
    /** Makes an access token. */
    addKey: (username: string, ...permissions: string[]) =>
      post("key", { username, permissions: permissions.join(" ") }),
    revoke: (key: string) => post("revoke", { key }),
    /** Makes notes, as internal/misskeytest/fakenotes.go has them. */
    addNotes: async (...notes: FakeNote[]): Promise<string[]> =>
      JSON.parse(await post("notes", { notes: JSON.stringify(notes) })),
    /** Sets the popular hashtags, in their order. */
    setHashtags: (...tags: { tag: string; usersCount: number }[]) =>
      post("hashtags", { tags: JSON.stringify(tags) }),
    /** Removes the notes of other tests, which everybody could see. */
    forgetNotes: () => post("forget-notes", {}),
    /** Makes users, as internal/misskeytest/fakeusers.go has them. */
    addUsers: (...users: FakeUser[]) =>
      post("users", { users: JSON.stringify(users) }),
    /** Has a user follow another one, or only ask to; both by name. */
    addFollow: (from: string, to: string, request = false) =>
      post("follow", { from, to, request: String(request) }),
    /** Makes notifications; internal/misskeytest/fakenotifications.go. */
    notify: async (...list: FakeNotification[]): Promise<string[]> =>
      JSON.parse(await post("notify", { notifications: JSON.stringify(list) })),
    /** How many notifications a user has not read. */
    unread: async (username: string): Promise<number> =>
      JSON.parse(await post("unread", { username })),
    /** Makes an endpoint fail, or work again without a status. */
    fail: (
      endpoint: string,
      { status = 0, code = "", retryAfter = 0, after = false } = {},
    ) =>
      post("fail", {
        endpoint,
        status: String(status),
        code,
        // Only once it has done what it was asked to.
        after: String(after),
        retryAfter: String(retryAfter),
      }),
    /** The endpoints called since the last time. */
    calls: async (): Promise<string[]> => JSON.parse(await post("calls", {})),
    /** The notes and files that came through the API. */
    written: async (): Promise<Written> =>
      JSON.parse(await post("written", {})),
    /** Sets the custom emoji: by name, further fields of each. */
    setEmojis: (emojis: Record<string, object>) =>
      post("emojis", { emojis: JSON.stringify(emojis) }),
    setLimits: (text: number, file: number) =>
      post("limits", { text: String(text), file: String(file) }),
    /** Lets it open streams, or refuse them, as it does by default. */
    setStreaming: (on: boolean) => post("streaming", { on: String(on) }),
    /** Breaks all streams off. */
    endStreams: () => post("end-streams", {}),
    /**
     * How many streams of an account are open, and how many have been so far.
     * Those of other tests may go on for a while.
     */
    streams: async (
      username: string,
    ): Promise<{ open: number; opened: number }> =>
      JSON.parse(await post("streams", { username })),
    setDown: (down: boolean) => post("down", { down: String(down) }),
    stop: () => server.stop(),
  };
}

export type Misskey = Awaited<ReturnType<typeof startMisskey>>;

/** Each worker has a database of Redis, so that they throttle apart. */
export const startMikao = (
  rendererPort: number,
  worker: number,
  origin: string,
  misskeyHosts: string[],
) =>
  Server.start([binary, "serve"], {
    ...database,
    MIKAO_REDIS_URL: `${process.env.MIKAO_TEST_REDIS_URL}/${worker % 16}`,
    MIKAO_LISTEN: "127.0.0.1:0",
    MIKAO_ORIGIN: origin,
    MIKAO_DEV_MISSKEY_HOSTS: misskeyHosts.join(),
    MIKAO_RENDERER_URL: `http://127.0.0.1:${rendererPort}`,
  });
