import type { Server } from "node:http";
import { type AddressInfo, connect } from "node:net";
import { afterEach, expect, test, vi } from "vitest";

import type { Rendered } from "../src/renderer/render";
import { createRenderServer } from "../src/renderer/server";
import { noAccounts, pages } from "./pages";

const log = vi.fn();
let server: Server;

async function start(renderView?: () => Rendered): Promise<string> {
  server = createRenderServer(log, renderView);
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done));
  return `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
}

afterEach(() => {
  server.closeAllConnections();
  server.close();
  log.mockClear();
});

const post = (url: string, body: string) =>
  fetch(`${url}/render`, { method: "POST", body });

test.each(pages)("renders $name", async (page) => {
  const url = await start();
  const response = await post(
    url,
    JSON.stringify({ theme: "dark", user: null, page, ...noAccounts }),
  );
  expect(response.status).toBe(200);
  const { html, head } = (await response.json()) as Rendered;
  expect(html).toMatch(/<h1[ >]/);
  expect(/<input[^>]*value="dark"[^>]*>/.exec(html)?.[0]).toContain(
    'checked=""',
  );
  expect(head.title).toContain("mikao");
  expect(log).not.toHaveBeenCalled();
});

test("is healthy only while rendering works", async () => {
  let url = await start();
  expect((await fetch(`${url}/healthz`)).status).toBe(200);
  server.closeAllConnections();
  server.close();
  url = await start(() => {
    throw new Error("broken");
  });
  expect((await fetch(`${url}/healthz`)).status).toBe(503);
});

test("a failed rendering is logged without any page data", async () => {
  const url = await start(() => {
    throw new TypeError("cannot show secret\nsecond secret");
  });
  const view = { page: { name: "front", data: { note: "secret" } } };
  const response = await post(url, JSON.stringify(view));
  expect(response.status).toBe(500);
  expect(await response.text()).not.toContain("secret");
  expect(log).toHaveBeenCalledWith(
    "error",
    "render failed",
    expect.objectContaining({ page: "front", error: "TypeError" }),
  );
  expect(JSON.stringify(log.mock.calls)).toContain("renderer.test.ts");
  expect(JSON.stringify(log.mock.calls)).not.toContain("secret");
});

test("refuses what it cannot use", async () => {
  const url = await start();
  expect((await post(url, "{")).status).toBe(400);
  expect((await post(url, "null")).status).toBe(500);
  expect((await post(url, " ".repeat(9 << 20))).status).toBe(413);
  expect((await fetch(`${url}/render`)).status).toBe(404);
  expect((await fetch(`${url}/other`)).status).toBe(404);
});

test("survives a client that leaves in the middle of a request", async () => {
  const url = await start();
  const closed = new Promise((done) =>
    server.once("connection", (socket) => socket.once("close", done)),
  );
  const client = connect(Number(new URL(url).port), "127.0.0.1", () => {
    client.write(
      "POST /render HTTP/1.1\r\nHost: a\r\nContent-Length: 9\r\n\r\n{",
    );
    setTimeout(() => client.destroy(), 20);
  });
  await closed;
  expect((await fetch(`${url}/healthz`)).status).toBe(200);
});
