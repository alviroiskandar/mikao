import { EyeOff, FileText } from "lucide-react";
import {
  type ComponentType,
  type MouseEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";

import { Problem, useReady } from "../Form";
import type { NoteFile } from "../pagedata.gen";
import { External } from "./External";
import {
  browsersShow,
  fileName,
  isAnimated,
  type Kind,
  kindOf,
  viewable,
} from "./files";
import { webUrl } from "./url";
import { moveTo, type Places, placeOf } from "./viewer/places";
import type { ViewerProps } from "./viewer/Viewer";

/** As many as Misskey allows; other servers may send more. */
const maxFiles = 16;
/** With more files, their covers have only words: icons make a page large. */
const maxSigns = 4;

/** The files of a note. */
export function Media({ files: given }: { files: NoteFile[] }) {
  const [all, setAll] = useState(false);
  // The ids of sensitive files that the reader wants to see.
  const [uncovered, setUncovered] = useState<ReadonlySet<string>>(new Set());
  const { open, close, view, videos, places, failed } = useViewer();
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
              view={view}
              videos={videos}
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
      {failed && (
        <Problem text="The viewer could not be loaded. Another click opens the original." />
      )}
      {open && (
        <open.Viewer
          files={viewable(given)}
          first={open.first}
          uncovered={uncovered}
          cover={cover}
          places={places}
          closed={close}
        />
      )}
    </>
  );
}

/** Opens the viewer with a file, and returns the focus to an element. */
type View = (file: NoteFile, opener: HTMLElement) => void;
/** The videos in the page, by the id of their file. */
type Videos = Map<string, HTMLVideoElement>;

/**
 * The viewer over the page, which the browser loads when it is first needed.
 * There is no function to open it before the script runs, nor if it cannot
 * be loaded: links then lead to the files.
 */
function useViewer() {
  const ready = useReady();
  const [open, setOpen] = useState<{
    Viewer: ComponentType<ViewerProps>;
    first: string;
    opener: HTMLElement;
  } | null>(null);
  const [failed, setFailed] = useState(false);
  const loading = useRef(false);
  const [videos] = useState<Videos>(() => new Map());
  const [places] = useState<Places>(() => new Map());

  async function view({ id }: NoteFile, opener: HTMLElement) {
    if (loading.current) return;
    loading.current = true;
    try {
      const { Viewer } = await import("./viewer/Viewer");
      // Nobody could stop those that play below it.
      for (const [other, video] of videos) {
        const place = placeOf(video);
        places.set(other, {
          ...place,
          playing: place.playing && other === id,
        });
        video.pause();
      }
      setOpen({ Viewer, first: id, opener });
    } catch {
      setFailed(true);
    }
    loading.current = false;
  }

  // The videos of the viewer have noted their places when it is gone.
  useEffect(() => {
    if (open !== null) return;
    for (const [id, place] of places) {
      const video = videos.get(id);
      if (video) moveTo(video, place);
    }
    places.clear();
  }, [open, places, videos]);

  return {
    failed,
    view: ready && !failed ? (view satisfies View) : undefined,
    open,
    close() {
      setOpen(null);
      // Not every browser gives links the focus when they are clicked.
      open?.opener.focus({ preventScroll: true });
    },
    videos,
    places,
  };
}

interface ItemProps {
  file: NoteFile;
  /** Whether its cover has an icon. */
  sign: boolean;
  shown: boolean;
  cover: (covered: boolean) => void;
  view: View | undefined;
  videos: Videos;
}

function Item({ file, sign, shown, cover, ...viewer }: ItemProps) {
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
      <Content file={file} kind={kind} {...viewer} />
      {file.sensitive && (
        <button type="button" onClick={() => cover(true)}>
          <EyeOff />
          Hide
        </button>
      )}
    </>
  );
}

interface ContentProps extends Pick<ItemProps, "file" | "view" | "videos"> {
  kind: Kind;
}

function Content({ file, kind, view, videos }: ContentProps): ReactNode {
  const url = webUrl(file.url);
  if (url === null) return <p>{fileName(file)} (no address)</p>;

  switch (kind) {
    case "image":
      return (
        <External
          url={url}
          className="image"
          {...opening(view && ((opener) => view(file, opener)))}
        >
          <Picture file={file} url={url} />
        </External>
      );
    case "video":
      return <Film file={file} url={url} view={view} videos={videos} />;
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

/** Animated images up to this size play in the page, in bytes. */
const maxPlaying = 10_000_000;

/**
 * An image, by its preview if there is one. That is missing or broken for some
 * files, as not every server can read each kind, and then the original shows.
 * Previews do not move, so animated images are their originals, except for
 * large ones and for readers who want no motion.
 */
function Picture({ file, url }: { file: NoteFile; url: URL }) {
  const [failed, setFailed] = useState<readonly string[]>([]);
  const preview = webUrl(file.thumbnailUrl)?.href;
  const original = browsersShow(file) ? url.href : undefined;
  const plays = isAnimated(file) && file.size > 0 && file.size <= maxPlaying;
  const known = (plays ? [original, preview] : [preview, original]).filter(
    (one) => one !== undefined,
  );
  const src = known.find((one) => !failed.includes(one)) ?? known.at(-1);
  const fail = useCallback(
    (one: string) =>
      setFailed((last) => (last.includes(one) ? last : [...last, one])),
    [],
  );
  // An image in the document may have failed before React listened.
  const check = useCallback(
    (image: HTMLImageElement | null) => {
      if (image?.complete && image.naturalWidth === 0) {
        const one = image.currentSrc || image.src;
        image.decode?.().catch(() => fail(one));
      }
    },
    [fail],
  );
  return (
    <picture>
      {plays && preview && !failed.includes(preview) && (
        <source media="(prefers-reduced-motion: reduce)" srcSet={preview} />
      )}
      <img
        {...size(file)}
        ref={check}
        src={src ?? url.href}
        alt={file.description || "Image without a description"}
        title={file.description || undefined}
        lang=""
        loading="lazy"
        decoding="async"
        referrerPolicy="no-referrer"
        onError={({ currentTarget: image }) =>
          fail(image.currentSrc || image.src)
        }
      />
    </picture>
  );
}

/**
 * What makes a link to a file open the viewer. Clicks that open a tab or a
 * menu are left to the browser.
 */
const opening = (view: ((opener: HTMLElement) => void) | undefined) =>
  view && {
    "aria-haspopup": "dialog" as const,
    onClick(event: MouseEvent<HTMLAnchorElement>) {
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
      }
      event.preventDefault();
      view(event.currentTarget);
    },
  };

interface FilmProps extends Pick<ItemProps, "file" | "view" | "videos"> {
  url: URL;
}

/**
 * A video in the page. A click on its picture opens the viewer until it is
 * played in the page; then all clicks on it are for its controls, which no
 * script can tell from the picture. Its name opens the viewer at any time.
 */
function Film({ file, url, view, videos }: FilmProps) {
  const [started, setStarted] = useState(false);
  const open =
    view &&
    ((opener: HTMLElement) => {
      setStarted(false);
      view(file, opener);
    });
  return (
    <figure>
      <div className="film">
        <video
          {...size(file)}
          ref={(video) => {
            if (video) videos.set(file.id, video);
            return () => void videos.delete(file.id);
          }}
          src={url.href}
          poster={webUrl(file.thumbnailUrl)?.href}
          aria-label={file.description || fileName(file)}
          controls
          playsInline
          preload="none"
          onPlay={() => setStarted(true)}
        />
        {open && !started && (
          // For the mouse and the finger. All others have the name.
          <button
            type="button"
            className="film-opener"
            tabIndex={-1}
            aria-hidden="true"
            onClick={({ currentTarget }) =>
              currentTarget.closest("figure")?.querySelector("a")?.click()
            }
          />
        )}
      </div>
      <figcaption>
        <Download file={file} url={url} open={open} />
      </figcaption>
    </figure>
  );
}

/** As notes.css has it, in pixels. */
const maxHeight = 480;

/**
 * The dimensions keep the place free until the file has loaded. They are no
 * higher than the styles allow, or there would be bars at the sides.
 */
function size({ width, height }: NoteFile) {
  if (width <= 0 || height <= 0) return { className: "unsized" };
  const scale = Math.min(1, maxHeight / height);
  return {
    width: Math.max(1, Math.round(width * scale)),
    height: Math.round(height * scale),
  };
}

interface DownloadProps {
  file: NoteFile;
  url: URL;
  /** Shows the file here, in place of leading to it. */
  open?: ((opener: HTMLElement) => void) | undefined;
}

function Download({ file, url, open }: DownloadProps) {
  return (
    <>
      <External url={url} {...opening(open)}>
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
