/**
 * Stands in for mikao, which refuses an operation of an account that does not say
 * which connection its page shows. All pages of these tests show "1".
 */
export function checkConnection(url: string, init: RequestInit = {}) {
  // What asks for the connection itself compares the id.
  if (!/^\/api\/v1\/accounts\/[^/]+\//.test(url)) return;
  const connection = new Headers(init.headers).get("Mikao-Connection");
  if (connection !== "1") throw new Error(`no connection: ${url}`);
}
