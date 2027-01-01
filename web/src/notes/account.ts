import { createContext, useContext } from "react";

import { webUrl } from "./url";

/**
 * The path of the pages of the account that the notes are read through,
 * such as "/a/alice@misskey.example". Whatever shows notes provides it.
 */
export const AccountPath = createContext("");

/** Makes the addresses that notes link to; docs/design/06-web.md. */
export function useAccountPages() {
  const base = useContext(AccountPath);
  return {
    /** Of the account's server. */
    host: base.slice(base.lastIndexOf("@") + 1),
    /** Writes the host like Go does, and that of the account as none. */
    nameOf: (username: string, host: string) => ({
      username,
      host: hostIn(base, host),
    }),
    home: `${base}/home`,
    scheduled: `${base}/scheduled`,
    note: (id: string) => `${base}/notes/${encode(id)}`,
    /** Who reacted to a note, with a certain reaction or with any. */
    reactions: (id: string, reaction = "") =>
      `${base}/notes/${encode(id)}/reactions${
        reaction && `?reaction=${encodeURIComponent(reaction)}`
      }`,
    write: `${base}/compose`,
    /** For a note about another one. */
    compose: (what: "reply" | "quote", id: string) =>
      `${base}/compose?${what}=${encode(id)}`,
    /**
     * Without a host, the user is one of the account's server. That is the
     * spelling Go uses; any other costs a redirect.
     */
    user: (username: string, host: string) => userPath(base, username, host),
    tag: (tag: string) => `${base}/tags/${encode(tag)}`,
    /** The page of a hashtag on the account's server. */
    tagThere: (tag: string) =>
      webUrl(
        `https://${base.slice(base.lastIndexOf("@") + 1)}/tags/${encode(tag)}`,
      ),
  };
}

/** The profile of a user on the pages of an account; see AccountPath. */
export const userPath = (base: string, username: string, host: string) =>
  `${base}/users/${encode(acct(username, hostIn(base, host)))}`;

export type AccountPages = ReturnType<typeof useAccountPages>;

export const acct = (username: string, host: string) =>
  host === "" ? username : `${username}@${host}`;

/** Writes a host like Go does, and that of the account as none. */
function hostIn(base: string, host: string): string {
  if (host === "") return "";
  const written = URL.parse(`https://${host}`)?.host ?? host;
  return written === base.slice(base.lastIndexOf("@") + 1) ? "" : written;
}

// encodeURIComponent throws on half a surrogate pair.
export const encode = (part: string) =>
  encodeURIComponent(part.toWellFormed()).replace(
    /%40|%3A/g,
    decodeURIComponent,
  );
