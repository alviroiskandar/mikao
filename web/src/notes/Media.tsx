import { EyeOff, FileText } from "lucide-react";
import { type ReactNode, useState } from "react";

import type { NoteFile } from "../pagedata.gen";
import { External } from "./External";
import { webUrl } from "./url";

/** As many as Misskey allows; other servers may send more. */
const maxFiles = 16;
/** With more files, their covers have only words: icons make a page large. */
const maxSigns = 4;

/** The files of a note. */
export function Media({ files: given }: { files: NoteFile[] }) {
  const [all, setAll] = useState(false);
  if (given.length === 0) return null;
  const files = all ? given : given.slice(0, maxFiles);
  const images = files.filter((file) => kindOf(file) === "image");
  const others = files.filter((file) => kindOf(file) !== "image");
  return (
    <>
      {images.length > 0 && (
        <ul className={images.length > 1 ? "media media-grid" : "media"}>
          {images.map((file) => (
            <li key={file.id}>
              <Item file={file} sign={given.length <= maxSigns} />
            </li>
          ))}
        </ul>
      )}
      {others.length > 0 && (
        <ul className="media">
          {others.map((file) => (
            <li key={file.id}>
              <Item file={file} sign={given.length <= maxSigns} />
            </li>
          ))}
        </ul>
      )}
      {files.length < given.length && (
        <button type="button" onClick={() => setAll(true)}>
          {given.length - files.length} more files
        </button>
      )}
    </>
  );
}

type Kind = "image" | "video" | "audio" | "file";

const images = /^image\/(png|apng|gif|jpeg|webp|avif|bmp|svg\+xml|x-icon)$/;

function kindOf({ type, thumbnailUrl }: NoteFile): Kind {
  if (type.startsWith("video/")) return "video";
  if (type.startsWith("audio/")) return "audio";
  // Browsers can show the thumbnail of images they cannot show.
  const shown = images.test(type) || webUrl(thumbnailUrl) !== null;
  return type.startsWith("image/") && shown ? "image" : "file";
}

function Item({ file, sign }: { file: NoteFile; sign: boolean }) {
  const [shown, setShown] = useState(!file.sensitive);
  const kind = kindOf(file);
  if (!shown) {
    // Nothing is loaded before the click.
    return (
      <button
        type="button"
        className="sensitive"
        onClick={() => setShown(true)}
      >
        {sign && <EyeOff />}
        <span>Sensitive {kind}, click to show</span>
      </button>
    );
  }
  return (
    <>
      <Content file={file} kind={kind} />
      {file.sensitive && (
        <button type="button" onClick={() => setShown(false)}>
          <EyeOff />
          Hide
        </button>
      )}
    </>
  );
}

function Content({ file, kind }: { file: NoteFile; kind: Kind }): ReactNode {
  const url = webUrl(file.url);
  if (url === null) return <p>{fileName(file)} (no address)</p>;
  const thumbnail = webUrl(file.thumbnailUrl)?.href;

  switch (kind) {
    case "image":
      return (
        <External url={url} className="image">
          <img
            {...size(file)}
            src={thumbnail ?? url.href}
            alt={file.description || "Image without a description"}
            title={file.description || undefined}
            lang=""
            loading="lazy"
            decoding="async"
            referrerPolicy="no-referrer"
          />
        </External>
      );
    case "video":
      return (
        <figure>
          <video
            {...size(file)}
            src={url.href}
            poster={thumbnail}
            aria-label={file.description || fileName(file)}
            controls
            playsInline
            preload="none"
          />
          <figcaption>
            <Download file={file} url={url} />
          </figcaption>
        </figure>
      );
    case "audio":
      return (
        <figure>
          {/* biome-ignore lint/a11y/useMediaCaption: Misskey has no captions */}
          <audio
            src={url.href}
            aria-label={file.description || fileName(file)}
            controls
            preload="none"
          />
          <figcaption>
            <Download file={file} url={url} />
          </figcaption>
        </figure>
      );
    case "file":
      return (
        <div className="with-sign notice">
          <FileText />
          <div>
            <Download file={file} url={url} />
          </div>
        </div>
      );
  }
}

/** The dimensions keep the place free until the file has loaded. */
function size({ width, height }: NoteFile) {
  return width > 0 && height > 0 ? { width, height } : { className: "unsized" };
}

function Download({ file, url }: { file: NoteFile; url: URL }) {
  return (
    <>
      <External url={url}>
        <bdi>{fileName(file)}</bdi>
      </External>{" "}
      <span className="muted">
        {/^[\w.+-]+\/[\w.+-]+$/.test(file.type) &&
          `${file.type}${file.size > 0 ? ", " : ""}`}
        {file.size > 0 && bytes(file.size)}
      </span>
      {file.description && (
        <p dir="auto" lang="">
          {file.description}
        </p>
      )}
    </>
  );
}

// Characters that change the direction can make "gpj.exe" look like an
// image.
const fileName = ({ name }: NoteFile) =>
  name.replace(/[\p{Cc}\p{Cf}]/gu, "") || "Unnamed file";

function bytes(size: number): string {
  if (size < 1000) return `${size} B`;
  if (size < 1_000_000) return `${(size / 1000).toFixed(1)} kB`;
  return `${(size / 1_000_000).toFixed(1)} MB`;
}
