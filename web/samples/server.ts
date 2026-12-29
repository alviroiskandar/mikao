import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";

import { createElement } from "react";
import { renderToString } from "react-dom/server";

import { provideLatex } from "../src/notes/Formula";
import * as latex from "../src/notes/latex";
import { images } from "./media";
import { samples } from "./notes";
import { Samples } from "./Samples";

// Shows the samples rendered as mikao renders pages, and under the same
// policy. "?theme=dark" sets the theme.

/** That of internal/web/web.go; web/e2e/notes.spec.ts compares them. */
const policy =
  "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src 'self' https:; media-src https:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'";

const types: Record<string, string> = {
  "/samples.js": "text/javascript",
  "/samples.css": "text/css",
  "/stix-two-math-math-400-normal.woff2": "font/woff2",
  "/twemoji.woff2": "font/woff2",
};

function documentOf(origin: string, theme: string): string {
  const html = renderToString(
    createElement(Samples, { samples: samples(`${origin}/media`) }),
  );
  return `<!DOCTYPE html>
<html lang="en" data-theme="${theme}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Samples of notes</title>
<link rel="icon" href="/media/cat.svg">
<link rel="stylesheet" href="/samples.css">
<script type="module" src="/samples.js"></script>
</head>
<body><div id="root">${html}</div></body>
</html>
`;
}

provideLatex(latex);
const server = createServer((request, response) => {
  const origin = `http://${request.headers.host}`;
  const { pathname, searchParams } = new URL(request.url ?? "/", origin);
  const image = images[pathname.replace("/media/", "")];
  const type = types[pathname];
  response.setHeader("Content-Security-Policy", policy);
  response.setHeader("Referrer-Policy", "same-origin");
  if (pathname === "/") {
    const chosen = searchParams.get("theme") ?? "";
    const theme = ["light", "dark"].includes(chosen) ? chosen : "system";
    response.setHeader("Content-Type", "text/html; charset=utf-8");
    response.end(documentOf(origin, theme));
  } else if (image !== undefined) {
    response.setHeader("Content-Type", "image/svg+xml");
    response.end(image);
  } else if (type !== undefined) {
    response.setHeader("Content-Type", type);
    response.end(
      readFileSync(new URL(`../browser${pathname}`, import.meta.url)),
    );
  } else {
    response.statusCode = 404;
    response.end();
  }
});

server.listen(
  Number(process.env.SAMPLES_PORT ?? 0),
  process.env.SAMPLES_HOST ?? "127.0.0.1",
  () => {
    const { port } = server.address() as AddressInfo;
    console.log(JSON.stringify({ msg: "listening", port }));
  },
);
