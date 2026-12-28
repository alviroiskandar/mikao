import {
  createServer,
  type IncomingMessage,
  type Server,
  type ServerResponse,
} from "node:http";

import type { View } from "../pagedata.gen";
import { render } from "./render";

// Above any view Go sends; a guard for the process's memory.
const maxRequestBytes = 8 << 20;

export type Log = (level: string, msg: string, fields?: object) => void;

/**
 * The renderer: POST /render turns a view into HTML, GET /healthz tells
 * whether rendering works. Views hold private notes, so neither they nor
 * error messages, which may quote them, are logged.
 */
export function createRenderServer(log: Log, renderView = render): Server {
  const server = createServer((request, response) => {
    answer(request, response, renderView, log).catch(() => {
      // The connection broke while the request was read.
      response.destroy();
    });
  });
  // Longer than Go keeps idle connections, so that Go never sends a
  // request on a connection that is being closed here.
  server.keepAliveTimeout = 60_000;
  return server;
}

async function answer(
  request: IncomingMessage,
  response: ServerResponse,
  renderView: typeof render,
  log: Log,
) {
  if (request.method === "GET" && request.url === "/healthz") {
    return check(response, renderView);
  }
  if (request.method !== "POST" || request.url !== "/render") {
    return refuse(response, 404);
  }

  const body = await read(request);
  if (body === undefined) return refuse(response, 413);

  let view: View;
  try {
    view = JSON.parse(body);
  } catch {
    return refuse(response, 400);
  }
  try {
    send(response, 200, renderView(view));
  } catch (error) {
    log("error", "render failed", {
      page: view?.page?.name,
      ...describe(error),
    });
    send(response, 500, {});
  }
}

function check(response: ServerResponse, renderView: typeof render) {
  try {
    renderView({
      theme: "system",
      user: null,
      page: { name: "front", data: {} },
      account: null,
      accounts: [],
    });
    send(response, 200, {});
  } catch {
    send(response, 503, {});
  }
}

async function read(request: IncomingMessage): Promise<string | undefined> {
  const chunks: Buffer[] = [];
  let size = 0;
  for await (const chunk of request.iterator({ destroyOnReturn: false })) {
    size += chunk.length;
    if (size > maxRequestBytes) return undefined;
    chunks.push(chunk);
  }
  return Buffer.concat(chunks).toString();
}

/** Answers a request whose body may be unread, which ends its connection. */
function refuse(response: ServerResponse, status: number) {
  response.setHeader("Connection", "close");
  send(response, status, {});
}

function send(response: ServerResponse, status: number, body: object) {
  const bytes = Buffer.from(JSON.stringify(body));
  response.writeHead(status, {
    "Content-Type": "application/json",
    "Content-Length": bytes.length,
  });
  response.end(bytes);
}

/** Where an error came from, without its message. */
function describe(error: unknown) {
  if (!(error instanceof Error)) return { error: typeof error };
  const stack = (error.stack ?? "")
    .split("\n")
    .filter((line) => /^\s+at /.test(line))
    .map((line) => line.trim());
  return { error: error.constructor.name, stack };
}
