/** A name that somebody is typing, and where it stands in the text. */
export interface Begun {
  /** Where the "@" is, and the end of what is typed. */
  from: number;
  to: number;
  /** Without the first "@", such as "" or "bob@miss". */
  name: string;
}

// An address of e-mail and a path of a URL have an "@" too. Misskey finds a name
// also right after letters of other scripts, Mastodon does not.
const written = String.raw`@((?:[A-Za-z0-9_][A-Za-z0-9_.-]*(?:@[\p{L}\p{M}\p{N}.:-]*)?)?)$`;
const begun = {
  misskey: new RegExp(`(?<![A-Za-z0-9_@/=.+-])${written}`, "u"),
  mastodon: new RegExp(
    String.raw`(?<![\p{L}\p{M}\p{N}_@/=.+-])` + written,
    "u",
  ),
};
const goesOn = /^[A-Za-z0-9_@]/;
/** Longer than any real name. */
const maxLength = 400;

/** Returns the name that ends at the cursor, or null if there is none. */
export function nameAt(
  text: string,
  cursor: number,
  like: keyof typeof begun,
): Begun | null {
  if (goesOn.test(text.slice(cursor, cursor + 1))) return null;
  const line = text.slice(Math.max(cursor - maxLength, 0), cursor);
  const found = begun[like].exec(line);
  if (found === null) return null;
  const [all, name = ""] = found;
  return { from: cursor - all.length, to: cursor, name };
}
