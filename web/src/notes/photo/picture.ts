import { type Frame, pixelsIn } from "./frame";
import { type Still, stillOf } from "./still";

/** A picture that the browser could read, small enough to keep many. */
export interface Picture {
  small: ImageBitmap;
  /** Of the whole, as one sees it: a camera can write it down turned. */
  width: number;
  height: number;
  /** What it is, if it can be cropped, or null. */
  still: Still | null;
}

/** The longer side of what is kept for showing it, in pixels. */
const maxShown = 1024;

let last: Promise<unknown> = Promise.resolve();

/**
 * Reads a picture from a file, or returns null if the browser cannot. The
 * policy of the pages allows no pictures from "blob:" or "data:", so it is drawn
 * on a canvas. One after another is read, as large ones take much memory.
 */
export function readPicture(file: File): Promise<Picture | null> {
  const reading = last.then(async () => {
    try {
      const still = await stillOf(file);
      if (still === null && !file.type.startsWith("image/")) return null;
      const whole = await createImageBitmap(file);
      const { width, height } = whole;
      const scale = Math.min(1, maxShown / Math.max(width, height));
      if (scale === 1) return { small: whole, width, height, still };
      try {
        const small = await createImageBitmap(whole, {
          resizeWidth: Math.max(1, Math.round(width * scale)),
          resizeHeight: Math.max(1, Math.round(height * scale)),
          resizeQuality: "high",
        });
        return { small, width, height, still };
      } finally {
        whole.close();
      }
    } catch {
      return null;
    }
  });
  last = reading;
  return reading;
}

/** Why a picture was not cropped, in words for the reader. */
export class CropError extends Error {}

/** As large as a canvas can be in every browser, in pixels. */
const safeArea = 4096 * 4096;
const quality = 0.95;
const endings: Record<string, string> = {
  "image/jpeg": "jpg",
  "image/png": "png",
  "image/webp": "webp",
};

/**
 * Cuts a part out of a picture. The new file has nothing else of the old one:
 * neither what the camera wrote down, such as the place, nor its own small copy
 * of the whole. It is smaller than the part was if the browser can write no
 * picture of that size.
 */
export async function cropped(
  file: File,
  still: Still,
  frame: Frame,
  ratio: number,
): Promise<{ file: File; smaller: boolean }> {
  if (!canBeRead(canvasOf(1, 1))) {
    throw new CropError(
      "This browser does not let mikao read what it draws, to protect you from being recognized. Allow it for this site, or crop the photo with another program.",
    );
  }
  let whole: ImageBitmap;
  try {
    whole = await createImageBitmap(file);
  } catch {
    throw new CropError("The browser could not read the photo again.");
  }
  try {
    const { x, y, width, height } = pixelsIn(frame, whole, ratio);
    let canvas = canvasOf(width, height);
    let smaller = false;
    if (!canBeRead(canvas)) {
      const scale = Math.min(1, Math.sqrt(safeArea / (width * height)));
      canvas = canvasOf(
        Math.max(1, Math.floor(width * scale)),
        Math.max(1, Math.floor(height * scale)),
      );
      if (scale === 1 || !canBeRead(canvas)) {
        throw new CropError("The photo is too large for this browser to crop.");
      }
      smaller = true;
    }
    canvas
      .getContext("2d")
      ?.drawImage(
        whole,
        x,
        y,
        width,
        height,
        0,
        0,
        canvas.width,
        canvas.height,
      );
    const blob = await written(canvas, still);
    // Phones have little memory for these.
    canvas.width = 0;
    const name = renamed(file.name, blob.type);
    return { file: new File([blob], name, { type: blob.type }), smaller };
  } finally {
    whole.close();
  }
}

function canvasOf(width: number, height: number): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  return canvas;
}

/**
 * Whether what is drawn can be read. A canvas that is too large stays empty
 * without a word, and some browsers give other colors on purpose.
 */
function canBeRead(canvas: HTMLCanvasElement): boolean {
  const context = canvas.getContext("2d");
  if (!context) return false;
  const [x, y] = [canvas.width - 1, canvas.height - 1];
  const color = [200, 100, 10, 255];
  try {
    context.fillStyle = "rgb(200 100 10)";
    context.fillRect(x, y, 1, 1);
    const { data } = context.getImageData(x, y, 1, 1);
    context.clearRect(x, y, 1, 1);
    // A little noise does no harm.
    return color.every((value, i) => Math.abs(value - (data[i] ?? 0)) < 9);
  } catch {
    return false;
  }
}

/** Writes a picture as what it was, if the browser can do that. */
async function written(canvas: HTMLCanvasElement, still: Still): Promise<Blob> {
  const as = (type: string) =>
    new Promise<Blob | null>((done) => canvas.toBlob(done, type, quality));
  if (still in endings) {
    const blob = await as(still);
    // Browsers write PNG in place of what they do not know.
    if (blob?.type === still) return blob;
  }
  const type = isTransparent(canvas) ? "image/png" : "image/jpeg";
  const blob = await as(type);
  if (blob?.type !== type) {
    throw new CropError("The browser could not write the cropped photo.");
  }
  return blob;
}

function isTransparent(canvas: HTMLCanvasElement): boolean {
  const context = canvas.getContext("2d");
  const { width, height } = canvas;
  const rows = 256;
  for (let y = 0; y < height; y += rows) {
    const { data } = context?.getImageData(
      0,
      y,
      width,
      Math.min(rows, height - y),
    ) ?? { data: [] };
    for (let i = 3; i < data.length; i += 4) {
      if ((data[i] ?? 255) < 255) return true;
    }
  }
  return false;
}

/** Gives a name the ending of a type, unless it has a fitting one. */
export function renamed(name: string, type: string): string {
  const ending = endings[type] ?? "";
  const [, base = name, old = ""] = /^(.+)\.([^.]*)$/.exec(name) ?? [];
  const now = old.toLowerCase();
  const fits =
    now === ending || (ending === "jpg" && ["jpeg", "jfif"].includes(now));
  return fits ? name : `${base}.${ending}`;
}
