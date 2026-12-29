import { accounts } from "./pages";

/**
 * Stands in for mikao, which refuses an operation of an account that does not say
 * which connection its page shows. All pages of these tests show "1"; what they ask of
 * another account has to say that one.
 */
export function checkConnection(url: string, init: RequestInit = {}) {
  // What asks for the connection itself compares the id.
  const address = /^\/api\/v1\/accounts\/([^/]+)\//.exec(url)?.[1];
  if (address === undefined) return;
  const connection = new Headers(init.headers).get("Mikao-Connection");
  const account = accounts.find((account) => account.address === address);
  if (connection !== (account?.id ?? "1"))
    throw new Error(`no connection: ${url}`);
}
