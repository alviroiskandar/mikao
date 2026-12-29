/** The sizes and places of photos in the viewer, in pixels. */
export interface Size {
  width: number;
  height: number;
}

/**
 * The size of a picture that shows as a whole, and is enlarged at most so many
 * times.
 */
export function fitted(picture: Size, area: Size, most = 1): Size {
  const ratio = Math.min(
    most,
    area.width / picture.width,
    area.height / picture.height,
  );
  return { width: picture.width * ratio, height: picture.height * ratio };
}

/** A place, from the middle of the area on. */
export interface Point {
  x: number;
  y: number;
}

/** How a photo shows: so many times enlarged, and with its middle there. */
export interface View extends Point {
  scale: number;
}

export const whole: View = { scale: 1, x: 0, y: 0 };

/** What is known of a photo and the area that it shows in. */
export interface Frame {
  area: Size;
  /** The size of the whole photo on the screen. */
  photo: Size;
  /** How often it has to be enlarged for its full size. */
  full: number;
}

export function frameOf(picture: Size, area: Size): Frame {
  const photo = fitted(picture, area);
  return { area, photo, full: picture.width / photo.width };
}

const between = (least: number, value: number, most: number) =>
  Math.max(least, Math.min(value, most));

/** Small photos can be enlarged, too. Files may lie about their size. */
export const largest = ({ full }: Frame) => between(4, 2 * full, 200);

/** How far the middle of a photo can go without leaving a gap at an edge. */
const room = (scale: number, { area, photo }: Frame): Size => ({
  width: Math.max(0, (photo.width * scale - area.width) / 2),
  height: Math.max(0, (photo.height * scale - area.height) / 2),
});

/** Keeps a photo on the screen, and between the whole and its largest. */
export function limited(view: View, frame: Frame): View {
  const scale = between(1, view.scale, largest(frame));
  const { width, height } = room(scale, frame);
  return {
    scale,
    // Never a negative zero.
    x: between(-width, view.x, width) + 0,
    y: between(-height, view.y, height) + 0,
  };
}

/**
 * Enlarges a photo. What was at one place is at another one then: with the
 * mouse at the same, and with two fingers where their middle has gone.
 */
export function zoomed(
  view: View,
  scale: number,
  frame: Frame,
  from: Point = { x: 0, y: 0 },
  to: Point = from,
): View {
  const next = between(1, scale, largest(frame));
  const ratio = next / view.scale;
  return limited(
    {
      scale: next,
      x: to.x - (from.x - view.x) * ratio,
      y: to.y - (from.y - view.y) * ratio,
    },
    frame,
  );
}

export const movedBy = (view: View, by: Point, frame: Frame): View =>
  limited({ ...view, x: view.x + by.x, y: view.y + by.y }, frame);

/** How large a double click makes a photo. */
export const closer = ({ full }: Frame) => between(2, full, 4);

/** Whether an enlarged photo goes on beyond the left (-1) or right (1) edge. */
export function goesOn(view: View, by: -1 | 1, frame: Frame): boolean {
  const { width } = room(view.scale, frame);
  // Less than a pixel is only a matter of rounding.
  return width + by * view.x >= 1;
}

/** Shows the same part after the area has another size. */
export const resized = (view: View, before: Frame, after: Frame): View =>
  limited(
    {
      scale: view.scale,
      x: view.x * (after.photo.width / before.photo.width),
      y: view.y * (after.photo.height / before.photo.height),
    },
    after,
  );
