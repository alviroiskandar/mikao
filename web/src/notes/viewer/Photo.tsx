import { useState } from "react";

import type { NoteFile } from "../../pagedata.gen";
import { External } from "../External";
import { browsersShow } from "../files";
import { webUrl } from "../url";
import type { Size, View } from "./zoom";

interface Props {
  file: NoteFile;
  url: URL;
  /** How large it shows, or null if nobody knows its size. */
  size: Size | null;
  view: View;
  /** Whether it is the one that is looked at. */
  current: boolean;
  failed: boolean;
  /** Is told the size of the photo, which its file may have wrong. */
  loaded: (size: Size) => void;
  fail: () => void;
}

/** A photo in full size, and its preview until that has come. */
export function Photo({
  file,
  url,
  size,
  view: { scale, x, y },
  current,
  failed,
  loaded,
  fail,
}: Props) {
  const [ready, setReady] = useState(false);
  const [preview, setPreview] = useState(
    webUrl(file.thumbnailUrl)?.href ?? null,
  );
  const shown = browsersShow(file);
  const missing = failed || !shown;
  return (
    <>
      {(!missing || preview) && (
        <div
          className={size ? "viewer-picture" : "viewer-picture unsized"}
          style={
            size
              ? {
                  ...size,
                  transform: `translate(${x}px, ${y}px) scale(${scale})`,
                }
              : undefined
          }
        >
          {preview && !ready && (
            <img
              src={preview}
              alt={missing ? describe(file) : ""}
              referrerPolicy="no-referrer"
              draggable={false}
              onError={() => setPreview(null)}
            />
          )}
          {!missing && (
            <img
              className={preview && !ready ? "viewer-coming" : undefined}
              src={url.href}
              alt={describe(file)}
              lang=""
              decoding="async"
              fetchPriority={current ? "high" : "low"}
              referrerPolicy="no-referrer"
              draggable={false}
              onLoad={({ currentTarget: { naturalWidth, naturalHeight } }) => {
                setReady(true);
                loaded({ width: naturalWidth, height: naturalHeight });
              }}
              onError={fail}
            />
          )}
        </div>
      )}
      {!missing && !ready && (
        <p className="viewer-message viewer-loading">Loading...</p>
      )}
      {missing && (
        <p className="viewer-message">
          {shown
            ? "The image could not be loaded."
            : "Browsers cannot show this image."}{" "}
          {preview && "This is its preview. "}
          <External url={url}>Open the original</External>
        </p>
      )}
    </>
  );
}

const describe = ({ description }: NoteFile) =>
  description || "Image without a description";
