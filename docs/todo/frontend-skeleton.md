# frontend-skeleton

Set up the React application, its Vite builds and the Node renderer, and
serve pages from Go with a client-rendered fallback.

## Why

Settles how Go, the renderer and the browser fit together before pages
are written.

## Scope

- `web/` in TypeScript, with lint, type check and unit tests in `make
  ci`.
- Renderer process, its request format, time limit and health check.
- Page data embedding, asset manifest, content security policy.
- A front page with title, description and canonical URL, and a
  not-found page.

## Design notes

- design.md sections 2 and 6, and the decision on the Node renderer.
- Embedded JSON must be safe against `</script>` and U+2028 in the data.
- The renderer must not log request bodies.

## Depends on

- `go-skeleton`

## Done when

- The front page arrives rendered and becomes interactive without
  hydration warnings.
- With the renderer stopped, the same page still works.
