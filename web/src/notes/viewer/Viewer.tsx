import {
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  EyeOff,
  X,
} from "lucide-react";
import {
  type MouseEvent,
  type ReactNode,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import type { NoteFile } from "../../pagedata.gen";
import { useWords } from "../../words";
import { External } from "../External";
import { kindOf } from "../files";
import { webUrl } from "../url";
import { Film } from "./Film";
import { Photo } from "./Photo";
import type { Places } from "./places";
import { useBack } from "./useBack";
import { useGestures } from "./useGestures";
import "./viewer.css";
import { fitted, type Size } from "./zoom";

export interface ViewerProps {
  /** Images and videos of a note, at least one. */
  files: NoteFile[];
  /** The id of the one to begin with. */
  first: string;
  /** The ids of sensitive files that the reader wants to see. */
  uncovered: ReadonlySet<string>;
  cover: (id: string, covered: boolean) => void;
  /** Where the videos stand in the page, and in the end where they stood here. */
  places: Places;
  closed: () => void;
}

/** What the browser has found out about a file. */
interface Found {
  size?: Size;
  failed?: boolean;
}

/** Shows the images and videos of a note over the page, one at a time. */
export function Viewer({
  files,
  first,
  uncovered,
  cover,
  places,
  closed,
}: ViewerProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  const { note } = useWords();
  const [shown, setShown] = useState(first);
  const [found, setFound] = useState<ReadonlyMap<string, Found>>(new Map());
  const { area, measure } = useArea();
  const opened = useRef(0);

  const last = files.length - 1;
  // The note may change meanwhile, and lose the file.
  const index = Math.max(
    files.findIndex((file) => file.id === shown),
    0,
  );
  const file = files[index] as NoteFile;
  const url = webUrl(file.url);
  const isCovered = ({ id, sensitive }: NoteFile) =>
    sensitive && !uncovered.has(id);
  const covered = isCovered(file);

  function go(to: number) {
    const next = files[Math.min(Math.max(to, 0), last)];
    if (next) setShown(next.id);
  }
  const { moved, isGesture, handlers } = useGestures({
    has: (by) => files[index + by] !== undefined,
    go: (by) => go(index + by),
  });

  function learn(id: string, more: Found) {
    setFound((before) =>
      new Map(before).set(id, { ...before.get(id), ...more }),
    );
  }

  const close = () => dialog.current?.close();
  useBack(close);
  usePageStill();
  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    // Not a button, which would react to the keys that are meant for all.
    element?.focus();
    opened.current = performance.now();
    return () => element?.close();
  }, []);

  function key(event: KeyboardEvent) {
    // Such belong to the browser.
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    // The controls of a video use the same keys.
    if (event.target instanceof HTMLMediaElement) return;
    const to = {
      ArrowLeft: index - 1,
      ArrowRight: index + 1,
      Home: 0,
      End: last,
    }[event.key];
    if (to === undefined) return;
    event.preventDefault();
    go(to);
  }
  const latestKey = useRef(key);
  useEffect(() => {
    latestKey.current = key;
  });
  useEffect(() => {
    // Of the document, as the focus is nowhere once a cover is gone.
    const listen = (event: KeyboardEvent) => latestKey.current(event);
    document.addEventListener("keydown", listen);
    return () => document.removeEventListener("keydown", listen);
  }, []);

  function click({ target }: MouseEvent) {
    if (isGesture()) return;
    // The second click of a double click in the page.
    if (performance.now() - opened.current < 400) return;
    if (target instanceof Element && target.matches(".viewer-slide")) close();
  }

  const kind = kindOf(file);
  const place = files.length > 1 ? `${index + 1} of ${files.length}` : "";
  const about = covered ? "" : file.description;
  const status = [
    `${words[kind]} ${place}`.trim(),
    covered && "It is marked as sensitive and covered.",
    about,
    found.get(file.id)?.failed && "It could not be loaded.",
  ];

  return (
    <dialog
      ref={dialog}
      className="viewer"
      tabIndex={-1}
      aria-label={`Images and videos of the ${note}`}
      aria-describedby={`${id}status ${id}help`}
      // React would tell a dialog around it of both; the browser does not.
      onCancel={(event) => event.stopPropagation()}
      onClose={(event) => {
        event.stopPropagation();
        closed();
      }}
    >
      <p id={`${id}status`} className="visually-hidden" role="status">
        {status.filter(Boolean).join(". ")}
      </p>
      <p id={`${id}help`} hidden>
        {files.length > 1 &&
          "The arrow keys show the next and the previous one, Home and End the first and the last. "}
        Escape closes this.
      </p>
      <div className="viewer-bar">
        <span className="viewer-place" aria-hidden="true">
          {place}
        </span>
        {!covered && url && (
          <External url={url} className="button plain" title="Original">
            <ExternalLink />
            <span className="visually-hidden">Open the original</span>
          </External>
        )}
        <Tool label="Close" keys="Escape" onClick={close}>
          <X />
        </Tool>
      </div>
      {/* biome-ignore lint/a11y/noStaticElementInteractions: the button and the escape key close it, too */}
      {/* biome-ignore lint/a11y/useKeyWithClickEvents: as above */}
      <div
        ref={measure}
        className={moved === null ? "viewer-area" : "viewer-area moving"}
        onClick={click}
        {...handlers}
      >
        {files.map((other, i) => {
          const address = webUrl(other.url);
          // Those beside it are there before one goes on.
          if (Math.abs(i - index) > 1 || address === null) return null;
          const { size: real, failed = false } = found.get(other.id) ?? {};
          const known = real ?? other;
          const isVideo = kindOf(other) === "video";
          // Small photos stay as they are, but videos fill the screen.
          const most = isVideo ? Number.POSITIVE_INFINITY : 1;
          const props = {
            file: other,
            url: address,
            size:
              area && known.width > 0 && known.height > 0
                ? fitted(known, area, most)
                : null,
            current: i === index,
            failed,
            loaded: (size: Size) => learn(other.id, { size }),
            fail: () => learn(other.id, { failed: true }),
          };
          return (
            <div
              key={other.id}
              className="viewer-slide"
              inert={i !== index}
              style={{
                transform: `translateX(calc(${(i - index) * 100}% + ${moved ?? 0}px))`,
              }}
            >
              {isCovered(other) ? (
                <button
                  type="button"
                  className="sensitive"
                  onClick={() => {
                    cover(other.id, false);
                    dialog.current?.focus();
                  }}
                >
                  <EyeOff />
                  <span>Sensitive {kindOf(other)}, click to show</span>
                </button>
              ) : isVideo ? (
                <Film {...props} places={places} />
              ) : (
                <Photo {...props} />
              )}
            </div>
          );
        })}
      </div>
      {files.length > 1 && (
        <>
          <Tool
            className="viewer-previous"
            label="Previous"
            keys="ArrowLeft"
            disabled={index === 0}
            onClick={() => go(index - 1)}
          >
            <ChevronLeft />
          </Tool>
          <Tool
            className="viewer-next"
            label="Next"
            keys="ArrowRight"
            disabled={index === last}
            onClick={() => go(index + 1)}
          >
            <ChevronRight />
          </Tool>
        </>
      )}
      {!covered && (about || file.sensitive) && (
        <div className="viewer-about">
          {about && (
            <p dir="auto" lang="">
              {about}
            </p>
          )}
          {file.sensitive && (
            <button type="button" onClick={() => cover(file.id, true)}>
              <EyeOff />
              Hide
            </button>
          )}
        </div>
      )}
    </dialog>
  );
}

const words = {
  image: "Image",
  video: "Video",
  audio: "Audio",
  file: "File",
};

interface ToolProps {
  label: string;
  /** The key that does the same, by its name in the browser. */
  keys: string;
  className?: string;
  /** It keeps the focus, for one may go back at once. */
  disabled?: boolean;
  onClick: () => void;
  children: ReactNode;
}

function Tool({
  label,
  keys,
  className = "",
  disabled = false,
  onClick,
  children,
}: ToolProps) {
  return (
    <button
      type="button"
      className={`plain ${className}`}
      title={label}
      aria-keyshortcuts={keys}
      aria-disabled={disabled}
      onClick={() => disabled || onClick()}
    >
      {children}
      <span className="visually-hidden">{label}</span>
    </button>
  );
}

/** The size of the area where the files show, which changes with the window. */
function useArea() {
  const [area, setArea] = useState<Size | null>(null);
  const measure = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const element = measure.current;
    if (element === null) return;
    const read = () =>
      setArea({ width: element.clientWidth, height: element.clientHeight });
    const observer = new ResizeObserver(read);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return { area, measure };
}

/** Keeps the page from scrolling, and from moving as its scroll bar goes. */
function usePageStill() {
  useLayoutEffect(() => {
    const page = document.documentElement;
    const hasBar = innerWidth > page.clientWidth;
    page.classList.add("under-viewer");
    page.classList.toggle("keeps-bar", hasBar);
    return () => page.classList.remove("under-viewer", "keeps-bar");
  }, []);
}
