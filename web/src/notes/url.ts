const maxLength = 2048;

/** Returns the parsed URL if a note may link to it or load it. */
export function webUrl(text: string): URL | null {
  if (text.length > maxLength) return null;
  const url = URL.parse(text);
  return url?.protocol === "https:" || url?.protocol === "http:" ? url : null;
}

const maxTail = 60;

/**
 * Describes where a URL leads. The host is as the browser understands it:
 * characters that only look like others show as "xn--".
 */
export function describeUrl(url: URL): string {
  const origin = `${url.protocol}//${url.host}`;
  const tail = url.pathname + url.search + url.hash;
  if (tail === "/") return origin;
  const characters = Array.from(readable(tail));
  if (characters.length <= maxTail) return origin + characters.join("");
  return `${origin}${characters.slice(0, maxTail).join("")}...`;
}

function readable(tail: string): string {
  try {
    const decoded = decodeURI(tail);
    // Characters that are invisible or change the direction stay encoded.
    return /[\p{C}\p{Z}]/u.test(decoded) ? tail : decoded;
  } catch {
    return tail;
  }
}
