import { EyeOff, FileText } from "lucide-react";
import { type ReactNode, useState } from "react";

import type { NoteFile } from "../pagedata.gen";
import { External } from "./External";
import { fileName, type Kind, kindOf } from "./files";
import { webUrl } from "./url";

/** As many as Misskey allows; other servers may send more. */
const maxFiles = 16;
/** With more files, their covers have only words: icons make a page large. */
const maxSigns = 4;

/** The files of a note. */
export function Media({ files: given }: { files: NoteFile[] }) {
  const [all, setAll] = useState(false);
  // The ids of sensitive files that the reader wants to see.
  const [uncovered, setUncovered] = useState<ReadonlySet<string>>(new Set());
  if (given.length === 0) return null;
  const files = all ? given : given.slice(0, maxFiles);
  const images = files.filter((file) => kindOf(file) === "image");
  const others = files.filter((file) => kindOf(file) !== "image");
  function cover(id: string, covered: boolean) {
    const now = new Set(uncovered);
    if (covered) now.delete(id);
    else now.add(id);
    setUncovered(now);
  }
  const list = (some: NoteFile[], className: string) =>
    some.length > 0 && (
      <ul className={className}>
        {some.map((file) => (
          <li key={file.id}>
            <Item
              file={file}
              sign={given.length <= maxSigns}
              shown={!file.sensitive || uncovered.has(file.id)}
              cover={(covered) => cover(file.id, covered)}
            />
          </li>
        ))}
      </ul>
    );
  return (
    <>
      {list(images, images.length > 1 ? "media media-grid" : "media")}
      {list(others, "media")}
      {files.length < given.length && (
        <button type="button" onClick={() => setAll(true)}>
          {given.length - files.length} more files
        </button>
      )}
    </>
  );
}

interface ItemProps {
  file: NoteFile;
  /** Whether its cover has an icon. */
  sign: boolean;
  shown: boolean;
  cover: (covered: boolean) => void;
}

function Item({ file, sign, shown, cover }: ItemProps) {
  const kind = kindOf(file);
  if (!shown) {
    // Nothing is loaded before the click.
    return (
      <button type="button" className="sensitive" onClick={() => cover(false)}>
        {sign && <EyeOff />}
        <span>Sensitive {kind}, click to show</span>
      </button>
    );
  }
  return (
    <>
      <Content file={file} kind={kind} />
      {file.sensitive && (
        <button type="button" onClick={() => cover(true)}>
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

function bytes(size: number): string {
  if (size < 1000) return `${size} B`;
  if (size < 1_000_000) return `${(size / 1000).toFixed(1)} kB`;
  return `${(size / 1_000_000).toFixed(1)} MB`;
}
