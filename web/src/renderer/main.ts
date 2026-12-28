import type { AddressInfo } from "node:net";

import { createRenderServer, type Log } from "./server";
import { startWatchdog } from "./watchdog";

const log: Log = (level, msg, fields) => {
  const time = new Date().toISOString();
  console.log(JSON.stringify({ time, level, msg, ...fields }));
};

startWatchdog();
const server = createRenderServer(log);
server.listen(
  Number(process.env.RENDERER_PORT ?? 3000),
  process.env.RENDERER_HOST ?? "127.0.0.1",
  () => {
    const { address, port } = server.address() as AddressInfo;
    log("info", "listening", { address, port });
  },
);

for (const signal of ["SIGINT", "SIGTERM"]) {
  process.once(signal, () => {
    log("info", "shutting down");
    server.close();
    server.closeIdleConnections();
  });
}
