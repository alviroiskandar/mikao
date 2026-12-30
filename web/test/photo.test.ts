import { expect, test } from "vitest";

import {
  type Corner,
  fitted,
  moved,
  pixelsIn,
  resized,
} from "../src/notes/photo/frame";
import { renamed } from "../src/notes/photo/picture";
import { stillOf } from "../src/notes/photo/still";

const text = (value: string) =>
  Uint8Array.from(value, (character) => character.charCodeAt(0));
const length = (value: number) =>
  new Uint8Array([value >> 24, value >> 16, value >> 8, value]);
const still = (...parts: (string | Uint8Array<ArrayBuffer>)[]) =>
  stillOf(
    new Blob(
      parts.map((part) => (typeof part === "string" ? text(part) : part)),
    ),
  );
const chunk = (type: string, size: number) =>
  [length(size), type, new Uint8Array(size + 4)] as const;
const png = "\x89PNG\r\n\x1a\n";
const webp = (kind: string, flags = 0) =>
  still("RIFF????WEBP", kind, length(0), new Uint8Array([flags, 0, 0, 0]));
const avif = (...brands: string[]) =>
  still(length(8 + 4 * brands.length), "ftyp", ...brands);

test("the bytes say whether a picture stands still", async () => {
  expect(await still("\xff\xd8\xff\xe1 and more")).toBe("image/jpeg");
  expect(await still("BM6")).toBe("image/bmp");
  const size = chunk("IHDR", 13);
  expect(await still(png, ...size, ...chunk("IDAT", 9))).toBe("image/png");
  expect(
    await still(png, ...size, ...chunk("acTL", 8), ...chunk("IDAT", 9)),
  ).toBe(null);
  // Colors can take much room before that.
  const colors = chunk("iCCP", 3_000_000);
  expect(await still(png, ...size, ...colors, ...chunk("acTL", 8))).toBe(null);
  expect(await still(png, ...size, ...colors, ...chunk("IDAT", 8))).toBe(
    "image/png",
  );
  expect(await still(png, ...size)).toBe(null);

  expect(await webp("VP8 ")).toBe("image/webp");
  expect(await webp("VP8L", 0xff)).toBe("image/webp");
  expect(await webp("VP8X", 0x10)).toBe("image/webp");
  expect(await webp("VP8X", 0x12)).toBe(null);
  expect(await avif("avif", "\0\0\0\0", "mif1", "miaf")).toBe("image/avif");
  expect(await avif("avif", "\0\0\0\0", "avis")).toBe(null);
  expect(await avif("avis", "\0\0\0\0", "avif")).toBe(null);
  expect(await avif("heic", "\0\0\0\0", "mif1")).toBe(null);

  for (const other of ["GIF87a", "GIF89a", "<svg", "", "\x89PN", "RIFF"]) {
    expect(await still(other), other).toBe(null);
  }
});

const some = { x: 0.2, y: 0.2, width: 0.4, height: 0.4 };
const near = (value: object, wanted: object) => {
  for (const [name, number] of Object.entries(wanted)) {
    expect(value[name as keyof typeof value], name).toBeCloseTo(number, 6);
  }
};

test("a frame stays within the photo", () => {
  near(moved(some, 0.1, -0.1), { x: 0.3, y: 0.1, width: 0.4, height: 0.4 });
  near(moved(some, 5, -5), { x: 0.6, y: 0, width: 0.4, height: 0.4 });
  near(resized(some, "topLeft", -5, -5, 0), {
    ...{ x: 0, y: 0, width: 0.6, height: 0.6 },
  });
  near(resized(some, "bottomRight", 5, 5, 0), {
    ...{ x: 0.2, y: 0.2, width: 0.8, height: 0.8 },
  });
  // The opposite corner stays, also when one is dragged past it.
  near(resized(some, "topLeft", 5, 5, 0), {
    ...{ x: 0.55, y: 0.55, width: 0.05, height: 0.05 },
  });
});

test("a frame keeps its shape", () => {
  const all: Corner[] = ["topLeft", "topRight", "bottomLeft", "bottomRight"];
  for (const shape of [0.3, 1, 2.5]) {
    const first = fitted(shape);
    for (const corner of all) {
      for (const by of [-5, -0.3, -0.01, 0.01, 0.3, 5]) {
        for (const [x, y] of [
          [by, 0],
          [0, by],
          [by, by],
        ] as const) {
          const { width, height, ...at } = resized(first, corner, x, y, shape);
          expect(width / height).toBeCloseTo(shape, 6);
          expect(Math.min(at.x, at.y)).toBeGreaterThanOrEqual(-1e-9);
          expect(at.x + width).toBeLessThanOrEqual(1 + 1e-9);
          expect(at.y + height).toBeLessThanOrEqual(1 + 1e-9);
        }
      }
    }
    // An arrow key does something in each direction.
    expect(resized(first, "bottomRight", 0, -0.01, shape)).not.toEqual(first);
    expect(resized(first, "bottomRight", -0.01, 0, shape)).not.toEqual(first);
  }
});

test("a frame is made of whole pixels of the photo", () => {
  const size = { width: 1001, height: 501 };
  expect(pixelsIn({ x: 0, y: 0, width: 1, height: 1 }, size, 0)).toEqual({
    ...{ x: 0, y: 0, ...size },
  });
  const square = pixelsIn(fitted(501 / 1001), size, 1);
  expect(square.width).toBe(square.height);
  expect(pixelsIn(some, { width: 1, height: 1 }, 16 / 9)).toEqual({
    x: 0,
    y: 0,
    width: 1,
    height: 1,
  });
});

test("a name gets the ending of what the file is by now", () => {
  expect(renamed("sun.png", "image/png")).toBe("sun.png");
  expect(renamed("sun.JPEG", "image/jpeg")).toBe("sun.JPEG");
  expect(renamed("a.b.avif", "image/jpeg")).toBe("a.b.jpg");
  expect(renamed("sun", "image/png")).toBe("sun.png");
  expect(renamed(".png", "image/jpeg")).toBe(".png.jpg");
});
