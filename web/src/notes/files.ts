import type { NoteFile } from "../pagedata.gen";
import { webUrl } from "./url";

export type Kind = "image" | "video" | "audio" | "file";

const images = /^image\/(png|apng|gif|jpeg|webp|avif|bmp|svg\+xml|x-icon)$/;

export function kindOf({ type, thumbnailUrl }: NoteFile): Kind {
  if (type.startsWith("video/")) return "video";
  if (type.startsWith("audio/")) return "audio";
  // Browsers can show the thumbnail of images they cannot show.
  const shown = images.test(type) || webUrl(thumbnailUrl) !== null;
  return type.startsWith("image/") && shown ? "image" : "file";
}

/** Whether it is an image that browsers can show, as far as one knows. */
export const browsersShow = ({ type }: NoteFile) =>
  images.test(type) || type === "image/*";

/** Whether it is of a kind that is there for moving pictures. */
export const isAnimated = ({ type }: NoteFile) =>
  type === "image/gif" || type === "image/apng";

// Characters that change the direction can make "gpj.exe" look like an
// image.
export const fileName = ({ name }: NoteFile) =>
  name.replace(/[\p{Cc}\p{Cf}]/gu, "") || "Unnamed file";

/** What the viewer shows, in the order of the page: the images first. */
export function viewable(files: NoteFile[]): NoteFile[] {
  const of = (kind: Kind) =>
    files.filter((file) => kindOf(file) === kind && webUrl(file.url) !== null);
  return [...of("image"), ...of("video")];
}
