/** A part of a picture, in fractions of its width and height. */
export interface Frame {
  x: number;
  y: number;
  width: number;
  height: number;
}

export const corners = {
  topLeft: "Top left corner",
  topRight: "Top right corner",
  bottomLeft: "Bottom left corner",
  bottomRight: "Bottom right corner",
} as const;
export type Corner = keyof typeof corners;

/** No side gets shorter than this. */
const least = 0.05;

const within = (value: number, min: number, max: number) =>
  Math.min(Math.max(value, min), max);

export const moved = (frame: Frame, x: number, y: number): Frame => ({
  ...frame,
  x: within(frame.x + x, 0, 1 - frame.width),
  y: within(frame.y + y, 0, 1 - frame.height),
});

/**
 * Moves a corner, and leaves the opposite one where it is. shape is the width
 * for a height of 1, both in fractions, or 0 for any.
 */
export function resized(
  frame: Frame,
  corner: Corner,
  x: number,
  y: number,
  shape: number,
): Frame {
  const left = corner === "topLeft" || corner === "bottomLeft";
  const top = corner === "topLeft" || corner === "topRight";
  const right = frame.x + frame.width;
  const bottom = frame.y + frame.height;
  const maxWidth = left ? right : 1 - frame.x;
  const maxHeight = top ? bottom : 1 - frame.y;
  const wider = left ? -x : x;
  const higher = top ? -y : y;
  let width = within(frame.width + wider, least, maxWidth);
  let height = within(frame.height + higher, least, maxHeight);
  if (shape > 0) {
    // It follows the direction in which one has moved further.
    const by = Math.abs(higher) * shape > Math.abs(wider);
    const most = Math.min(maxWidth, maxHeight * shape);
    const min = Math.min(Math.max(least, least * shape), most);
    width = within(
      by ? (frame.height + higher) * shape : frame.width + wider,
      min,
      most,
    );
    height = width / shape;
  }
  return {
    x: left ? right - width : frame.x,
    y: top ? bottom - height : frame.y,
    width,
    height,
  };
}

/** A frame in the middle, of a shape or, for 0, that of the picture. */
export function fitted(shape: number): Frame {
  const most = 0.85;
  const width = shape > 0 ? Math.min(most, most * shape) : 0.8;
  const height = shape > 0 ? width / shape : 0.8;
  return { x: (1 - width) / 2, y: (1 - height) / 2, width, height };
}

/**
 * The pixels in a frame. ratio is that of the width to the height which they
 * must have, or 0.
 */
export function pixelsIn(
  frame: Frame,
  size: { width: number; height: number },
  ratio: number,
) {
  let width = within(Math.round(frame.width * size.width), 1, size.width);
  let height = within(Math.round(frame.height * size.height), 1, size.height);
  if (ratio > 0) {
    height = within(Math.round(width / ratio), 1, size.height);
    width = within(Math.round(height * ratio), 1, size.width);
  }
  return {
    x: within(Math.round(frame.x * size.width), 0, size.width - width),
    y: within(Math.round(frame.y * size.height), 0, size.height - height),
    width,
    height,
  };
}
