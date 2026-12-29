import { useEffect, useRef } from "react";

import type { NoteFile } from "../../pagedata.gen";
import { External } from "../External";
import { fileName } from "../files";
import { webUrl } from "../url";
import { moveTo, type Places, placeOf } from "./places";
import type { Size } from "./zoom";

interface Props {
  file: NoteFile;
  url: URL;
  size: Size | null;
  /** Whether it is the one that is looked at. */
  current: boolean;
  places: Places;
  failed: boolean;
  loaded: (size: Size) => void;
  fail: () => void;
}

/** A video. It plays by itself only if it did so in the page. */
export function Film({
  file,
  url,
  size,
  current,
  places,
  failed,
  loaded,
  fail,
}: Props) {
  const video = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    const element = video.current;
    if (element === null || !current) return;
    const place = places.get(file.id);
    if (place) moveTo(element, place);
    // The browser may refuse, and then it waits for the reader.
    if (place?.playing) element.play().catch(() => {});
    return () => {
      element.pause();
      places.set(file.id, placeOf(element));
    };
  }, [current, file.id, places]);

  if (failed) {
    return (
      <p className="viewer-message">
        The video could not be loaded.{" "}
        <External url={url}>Open the original</External>
      </p>
    );
  }
  return (
    // biome-ignore lint/a11y/useMediaCaption: notes have no captions
    <video
      ref={video}
      className={size ? "viewer-film" : "viewer-film unsized"}
      style={size ?? undefined}
      src={url.href}
      poster={webUrl(file.thumbnailUrl)?.href}
      aria-label={file.description || fileName(file)}
      controls
      playsInline
      preload={current ? "metadata" : "none"}
      onLoadedMetadata={({ currentTarget: { videoWidth, videoHeight } }) =>
        loaded({ width: videoWidth, height: videoHeight })
      }
      onError={fail}
    />
  );
}
