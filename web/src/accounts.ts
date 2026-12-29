import { createContext, useContext } from "react";

import { tell } from "./happened";
import type { Account, ConnectionState, Party, View } from "./pagedata.gen";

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

/** How many colours frame.css has for accounts. */
const hues = 8;

/**
 * The class for the colour of an account. It goes by the place in the list,
 * so that the first eight all differ. A new account comes last and changes
 * none of the others.
 */
export const hueOf = ({ id }: Pick<Account, "id">, all: Account[]) =>
  `hue-${
    Math.max(
      all.findIndex((account) => account.id === id),
      0,
    ) % hues
  }`;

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

const prefix = "mikao:";
const readerKey = `${prefix}reader`;

/** Whose pages this document shows; undefined until that is known. */
let reader: string | null | undefined;

/** Another tab may have logged out since, and removed everything. */
const isStillReader = () =>
  reader === undefined ||
  (reader !== null && localStorage.getItem(readerKey) === reader);

/**
 * Whether the browser still names the reader of this document. It does not
 * after a logout in any tab, once somebody else has logged in, or if it keeps
 * nothing at all.
 */
export function isReader(): boolean {
  try {
    return (
      typeof reader === "string" && localStorage.getItem(readerKey) === reader
    );
  } catch {
    return false;
  }
}

/** Tells when another tab has changed that. Returns the end of it. */
export function watchReader(): () => void {
  const look = ({ key }: StorageEvent) => {
    if ((key === null || key === readerKey) && !isReader()) {
      tell({ what: "forgotten" });
    }
  };
  addEventListener("storage", look);
  return () => removeEventListener("storage", look);
}

/**
 * Must be told of every view. If nobody is logged in any more, or somebody
 * else, it removes all that was kept for accounts: others may use the
 * browser. It does not matter where the session has ended.
 */
export function noticeReader({ user, page }: Pick<View, "user" | "page">) {
  // mikao may have failed to find out who it is.
  if (page.name === "server-error") return;
  try {
    if (user === null || localStorage.getItem(readerKey) !== user.name) {
      forgetAccounts();
    }
    reader = user?.name ?? null;
    if (user !== null) localStorage.setItem(readerKey, user.name);
  } catch {
    // The browser keeps nothing.
  }
}

const stored = () =>
  Object.keys(localStorage).filter((key) => key.startsWith(prefix));

/** Removes what was kept for all accounts, and keeps nothing from now on. */
export function forgetAccounts() {
  reader = null;
  try {
    for (const key of stored()) localStorage.removeItem(key);
  } catch {
    // Then there is nothing.
  }
  tell({ what: "forgotten" });
}

/** Whether something is kept for any account, which a logout would lose. */
export function isAnythingKept(): boolean {
  try {
    return stored().some((key) => key !== readerKey);
  } catch {
    return false;
  }
}

/**
 * What this browser keeps for an account, such as drafts. Anything that
 * belongs to an account must be kept here and nowhere else in the
 * browser: tabs with other accounts share its storage. It is stored
 * under the id of the connection, since another user of mikao may have
 * connected the same account in the same browser.
 */
export function accountStorage({ id }: Pick<Account, "id">) {
  const key = (name: string) => `${prefix}${id}:${name}`;
  return {
    /** Returns null if there is nothing. */
    get(name: string): string | null {
      try {
        return localStorage.getItem(key(name));
      } catch {
        return null;
      }
    },
    /**
     * Returns false if the browser does not allow it or has no room, or if
     * the reader has logged out in another tab.
     */
    set(name: string, value: string): boolean {
      try {
        if (!isStillReader()) return false;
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
