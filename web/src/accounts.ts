import { createContext, useContext } from "react";

import type { Account, ConnectionState, Party } from "./pagedata.gen";

/** The accounts of the reader. */
interface Accounts {
  /** The one whose page is shown, or null on other pages. */
  current: Account | null;
  /** The oldest first. */
  all: Account[];
}

export const AccountsContext = createContext<Accounts>({
  current: null,
  all: [],
});
export const useAccounts = () => useContext(AccountsContext);

/** Under which all pages of an account are. An address needs no escapes. */
export const accountPath = ({ address }: Pick<Account, "address">) =>
  `/a/${address}`;

/** Under which the JSON API has the operations of an account. */
export const accountApi = ({ address }: Pick<Account, "address">) =>
  `/accounts/${address}`;

/** Says in a few words what is wrong with a connection, or nothing. */
export const problemOf = (state: ConnectionState) =>
  ({ active: "", disabled: "disabled", invalid: "needs a new key" })[state];

/** Says why a connection cannot be used. */
export function explain(state: ConnectionState, disabledBy: Party | null) {
  if (state === "active") return "This account can be used.";
  if (state === "invalid") {
    return "The server no longer accepts the access token. The account needs a new one.";
  }
  return disabledBy === "administrator"
    ? "An administrator has disabled this account. Only an administrator can enable it again."
    : "You have disabled this account.";
}

/**
 * What this browser keeps for an account, such as drafts. Anything that
 * belongs to an account must be kept here and nowhere else in the
 * browser: tabs with other accounts share its storage. It is stored
 * under the id of the connection, since another user of mikao may have
 * connected the same account in the same browser.
 */
export function accountStorage({ id }: Pick<Account, "id">) {
  const key = (name: string) => `mikao:${id}:${name}`;
  return {
    /** Returns null if there is nothing. */
    get(name: string): string | null {
      try {
        return localStorage.getItem(key(name));
      } catch {
        return null;
      }
    },
    /** Returns false if the browser does not allow it or has no room. */
    set(name: string, value: string): boolean {
      try {
        localStorage.setItem(key(name), value);
        return true;
      } catch {
        return false;
      }
    },
    remove(name: string) {
      try {
        localStorage.removeItem(key(name));
      } catch {
        // Then there is nothing.
      }
    },
  };
}
