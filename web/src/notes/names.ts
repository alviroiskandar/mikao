import { type MfmNode, parse } from "mfm-js";

import type { Account, Target } from "../pagedata.gen";
import { acct } from "./account";
import type { Draft } from "./draft";
import { namesIn } from "./length";
import { isOwn } from "./writes";

interface Name {
  username: string;
  /** Empty for a user of the account's server. */
  host: string;
}

/** How many a reply names besides the author. Go counts so, too. */
const maxOthers = 20;
/** Misskey's own limit; no longer text has markup. */
const maxLength = 8192;

const hostOf = ({ address }: Account) =>
  address.slice(address.lastIndexOf("@") + 1).toLowerCase();

/** In lower case, and without the host if it is that of the account. */
function keyOf({ username, host }: Name, own: string) {
  const at = host.toLowerCase();
  return acct(username.toLowerCase(), at === own ? "" : at);
}

function mentionsIn(text: string): { username: string; host: string | null }[] {
  if (text.length > maxLength) return [];
  let nodes: MfmNode[];
  try {
    nodes = parse(text);
  } catch {
    return [];
  }
  const found: { username: string; host: string | null }[] = [];
  const look = (nodes: MfmNode[]) => {
    for (const node of nodes) {
      if (node.type === "mention") found.push(node.props);
      look(node.children ?? []);
    }
  };
  look(nodes);
  return found;
}

/**
 * Those whose names a reply begins with: the author of the other note and all
 * whom it names, but not the account itself. A reply to a direct note has
 * exactly those who get it, as another name could send it to somebody else.
 */
export function namesFor(
  target: Target | null,
  account: Account,
): { names: Name[]; omitted: number } {
  if (target === null || target.quote) return { names: [], omitted: 0 };
  const { note, recipients } = target;
  if (account.can.namesRecipients || note.visibility === "specified") {
    return { names: recipients, omitted: target.omitted };
  }
  const own = hostOf(account);
  const seen = new Set([account.address.toLowerCase().split("@")[0]]);
  const names = [
    note.author,
    ...mentionsIn(note.text).map(({ username, host }) => ({
      username,
      // Without a host, it is a user of the author's server.
      host: host ?? note.author.host,
    })),
  ].filter((name) => {
    const key = keyOf(name, own);
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
  const most = isOwn(note, account) ? maxOthers : maxOthers + 1;
  return {
    names: names
      .slice(0, most)
      .map((name) =>
        name.host.toLowerCase() === own ? { ...name, host: "" } : name,
      ),
    omitted: Math.max(names.length - most, 0),
  };
}

/** The names as a text begins with them. */
export const written = (names: Name[]) =>
  names.map(({ username, host }) => `@${acct(username, host)} `).join("");

/**
 * Whom a text names, as the account's server reads it. Misskey goes by its
 * markup, which has names also right after letters of other scripts.
 */
const namedIn = (text: string, account: Account): Name[] =>
  account.can.namesRecipients || text.length > maxLength
    ? namesIn(text)
    : mentionsIn(text).map(({ username, host }) => ({
        username,
        host: host ?? "",
      }));

/** Whether a text names a user. */
export function isNamed(name: Name, text: string, account: Account) {
  const own = hostOf(account);
  return namedIn(text, account).some(
    (other) => keyOf(other, own) === keyOf(name, own),
  );
}

/**
 * Whom a direct note names besides its recipients and the account itself.
 * Misskey also sends it to those whom its warning or a choice of its poll names.
 */
export function othersIn(
  { text, cw, poll, recipients }: Draft,
  account: Account,
): Name[] {
  const own = hostOf(account);
  const parts = account.can.namesRecipients
    ? [text]
    : [text, cw ?? "", ...(poll?.choices ?? [])];
  const seen = new Set(recipients.map((user) => keyOf(user, own)));
  seen.add(account.address.toLowerCase().split("@")[0] ?? "");
  return parts
    .flatMap((part) => namedIn(part, account))
    .filter((name) => {
      const key = keyOf(name, own);
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });
}

/** Leaves out those of the names in front that are not of these users. */
export function withoutOthers(
  text: string,
  names: string,
  users: Name[],
  account: Account,
) {
  const own = hostOf(account);
  const kept = users.map((user) => keyOf(user, own));
  return namesIn(names)
    .filter((name) => !kept.includes(keyOf(name, own)))
    .reduce((left, name) => withoutName(left, name, account), text);
}

/** Takes a user out of the names that a text begins with. */
export function withoutName(text: string, user: Name, account: Account) {
  const own = hostOf(account);
  const begin = /^(?:@[^\s@]+(?:@[^\s@]+)?(?:\s+|$))*/.exec(text)?.[0] ?? "";
  const rest = begin.replace(
    /@([^\s@]+)(?:@([^\s@]+))?(?:\s+|$)/g,
    (all, username, host = "") =>
      keyOf({ username, host }, own) === keyOf(user, own) ? "" : all,
  );
  return rest + text.slice(begin.length);
}
