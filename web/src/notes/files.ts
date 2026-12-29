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

// Characters that change the direction can make "gpj.exe" look like an
// image.
export const fileName = ({ name }: NoteFile) =>
  name.replace(/[\p{Cc}\p{Cf}]/gu, "") || "Unnamed file";
