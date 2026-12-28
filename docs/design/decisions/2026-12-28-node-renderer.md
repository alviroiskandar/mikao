# 2026-12-28: React is rendered by an internal Node process

Pages are rendered on the server by a Node process that only `mikao
serve` can reach. If it fails, the browser renders the page.

Rejected:

- A JavaScript engine inside the Go process. goja's support for ES6 and
  later is incomplete and it has no event loop of its own; v8go needs
  cgo, which would end static builds.
- Prebuilt public pages with a client-rendered application. It is
  simpler and equally good for search engines, but pages behind the
  login would not be rendered on the server.

Cost: a second runtime to deploy, and every component must render the
same on the server and in the browser.
