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
