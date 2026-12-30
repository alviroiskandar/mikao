/** The kinds of pictures that can be cropped. */
export type Still =
  "image/jpeg" | "image/png" | "image/webp" | "image/avif" | "image/bmp";

/** Real files have a few dozen parts before their picture. */
const maxChunks = 10_000;

/**
 * Returns what kind of picture a file is, or null if it may move or is
 * nothing that can be cropped: only the first picture would be left of it. The
 * bytes say so, as the type that a browser tells comes from the name.
 */
export async function stillOf(file: Blob): Promise<Still | null> {
  const start = await bytes(file, 0, 4096);
  const text = (from: number, to: number) =>
    String.fromCharCode(...start.subarray(from, to));
  if (start[0] === 0xff && start[1] === 0xd8 && start[2] === 0xff) {
    return "image/jpeg";
  }
  if (text(0, 8) === "\x89PNG\r\n\x1a\n") {
    return (await isStillPng(file)) ? "image/png" : null;
  }
  if (text(0, 4) === "RIFF" && text(8, 12) === "WEBP") {
    const kind = text(12, 16);
    const moves = ((start[20] ?? 0) & 0x02) !== 0;
    return ["VP8 ", "VP8L"].includes(kind) || (kind === "VP8X" && !moves)
      ? "image/webp"
      : null;
  }
  if (text(4, 8) === "ftyp") {
    const size = numberAt(start, 0);
    // All that the file claims to be, after the length and "ftyp".
    const brands: string[] = [];
    for (let at = 8; at < Math.min(size, start.length); at += 4) {
      brands.push(text(at, at + 4));
    }
    return size <= start.length &&
      brands.includes("avif") &&
      !brands.includes("avis")
      ? "image/avif"
      : null;
  }
  return text(0, 2) === "BM" ? "image/bmp" : null;
}

const bytes = async (file: Blob, from: number, to: number) =>
  new Uint8Array(await file.slice(from, to).arrayBuffer());

const numberAt = (data: Uint8Array, at: number) =>
  data.length < at + 4
    ? 0
    : new DataView(data.buffer, data.byteOffset).getUint32(at);

/** One that moves says so before its first picture. */
async function isStillPng(file: Blob): Promise<boolean> {
  let at = 8;
  for (let n = 0; n < maxChunks; n++) {
    const head = await bytes(file, at, at + 8);
    if (head.length < 8) return false;
    const type = String.fromCharCode(...head.subarray(4));
    if (type === "IDAT") return true;
    if (type === "acTL") return false;
    // The length, the type and a checksum are around the content.
    at += numberAt(head, 0) + 12;
  }
  return false;
}
