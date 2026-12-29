import type { Composer } from "../pagedata.gen";
import { acct } from "./account";
import type { Recipient } from "./draft";

// What counts on servers that count as Mastodon does. Go has the same in
// internal/mastodon/length.go, and testdata/lengths.json there has samples for
// both.
const entities =
  /(https?:\/\/(?:[\p{L}\p{N}_-]+\.)+\p{L}[\p{L}\p{N}-]*(?::\d+)?(?:[/?#][^\s<>"]*)?)|(@[a-z0-9_]+(?:[.-]+[a-z0-9_]+)*)(@[\p{L}\p{N}_]+(?:[.-]+[\p{L}\p{N}_]+)*)?/giu;
const word = /[\p{L}\p{M}\p{N}_]/u;

let segmenter: Intl.Segmenter | undefined;

/** Counts what looks like a character to a reader. */
function characters(text: string) {
  segmenter ??= new Intl.Segmenter(undefined, { granularity: "grapheme" });
  let n = 0;
  for (const _ of segmenter.segment(text)) n++;
  return n;
}

/** Leaves out what ends the sentence and not the address. */
function withoutEnd(url: string): string {
  const count = (sign: string) => url.split(sign).length;
  if (!/[.,;:!?'")\]}]$/.test(url)) return url;
  if (url.endsWith(")") && count("(") >= count(")")) return url;
  return withoutEnd(url.slice(0, -1));
}

function countLikeMastodon(text: string, urlLength: number): number {
  let total = 0;
  let from = 0;
  entities.lastIndex = 0;
  for (
    let found = entities.exec(text);
    found !== null;
    found = entities.exec(text)
  ) {
    const [, url, name = ""] = found;
    const before = [...text.slice(0, found.index)].at(-1) ?? "";
    if (
      word.test(before) ||
      (before && (url ? "@$#" : "=/").includes(before))
    ) {
      // A part of something else. A word after its first sign is one as well.
      entities.lastIndex = found.index + 1;
      continue;
    }
    total += characters(text.slice(from, found.index));
    total += url ? urlLength : name.length;
    from = found.index + (url ? withoutEnd(url) : found[0]).length;
    entities.lastIndex = from;
  }
  return total + characters(text.slice(from));
}

/**
 * Counts the characters of a text with its content warning as the server does.
 * Misskey takes an emoji for several, and does not count the warning.
 */
export const lengthOf = (
  text: string,
  cw: string | null,
  { urlLength }: Pick<Composer, "urlLength">,
) =>
  urlLength > 0
    ? countLikeMastodon(text, urlLength) + characters(cw ?? "")
    : Array.from(text).length;

/** The users whom a text names, as they are written there. */
export const namesIn = (text: string) =>
  [...text.matchAll(entities)]
    .filter(({ index, 1: url }) => {
      if (url) return false;
      const before = [...text.slice(0, index)].at(-1) ?? "";
      return !word.test(before) && !"=/".includes(before || " ");
    })
    .map(([, , name = "", host = ""]) => ({
      username: name.slice(1),
      host: host.slice(1),
    }));

/**
 * The text as mikao sends it to a server on which a note reaches only those
 * whom it names: with the names of the recipients in front that it lacks.
 */
export function withNames(text: string, recipients: Recipient[]): string {
  const inText = namesIn(text).map(({ username, host }) =>
    acct(username, host).toLowerCase(),
  );
  const missing = recipients
    .map(({ username, host }) => acct(username, host))
    .filter((name) => !inText.includes(name.toLowerCase()))
    .map((name) => `@${name}`);
  return missing.length === 0 ? text : `${missing.join(" ")} ${text}`.trimEnd();
}
