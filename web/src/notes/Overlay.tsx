import { X } from "lucide-react";
import {
  type ReactNode,
  type RefObject,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
} from "react";

import "./overlay.css";

interface Props {
  title: ReactNode;
  children: ReactNode;
  /** Runs once it has closed, or right before the page removes it. */
  closed: () => void;
  /** Whether it may close now. It can ask the reader. */
  mayClose?: (() => boolean) | undefined;
  /** Lies beside what opened it, where there is room for that. */
  beside?: boolean;
  /** Gets the focus afterwards, in place of what had it before. */
  next?: RefObject<HTMLElement | null> | undefined;
}

/** From the edges of the screen, in pixels. */
const margin = 8;

/**
 * Lies over the page, as a sheet from the bottom on small screens. It is a
 * modal dialog: the browser keeps the focus in it, returns it afterwards,
 * closes the topmost one with the escape key, and shows it above everything,
 * whatever the page around it clips. Render it only while it is open.
 */
export function Overlay({
  title,
  children,
  closed,
  mayClose = () => true,
  beside = false,
  next,
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const pressedOutside = useRef(false);
  const id = useId();

  // A layout effect ends while the dialog is still in the page, which the
  // browser needs to return the focus.
  useLayoutEffect(() => {
    const { current } = dialog;
    if (current === null) return;
    const from = document.activeElement;
    // Safari gives no focus to a button that is clicked.
    const opener =
      from && from !== document.body ? from : current.parentElement;
    const place = opener?.getBoundingClientRect();
    current.showModal();
    if (beside && place) putBeside(current, place);
    return () => current.close();
  }, [beside]);
  // Later, as React puts the focus back where it was before the change.
  useEffect(() => () => next?.current?.focus(), [next]);

  useEffect(() => followKeyboard(dialog.current), []);

  const close = () => {
    if (mayClose()) dialog.current?.close();
  };
  return (
    <dialog
      ref={dialog}
      className={beside ? "overlay beside" : "overlay"}
      aria-labelledby={id}
      // Browsers let a page refuse only the first escape key in a row.
      onKeyDown={(event) => {
        const { target, currentTarget, key, nativeEvent } = event;
        if (key !== "Escape" || nativeEvent.isComposing) return;
        // Another dialog may lie over this one.
        if ((target as Element).closest("dialog") !== currentTarget) return;
        // The browser empties it first.
        if (target instanceof HTMLInputElement && target.type === "search") {
          if (target.value !== "") return;
        }
        event.preventDefault();
        close();
      }}
      // Files that were not chosen after all send the same event.
      onCancel={(event) => {
        if (event.target !== event.currentTarget) return;
        if (!mayClose()) event.preventDefault();
      }}
      onClose={(event) => {
        if (event.target === event.currentTarget) closed();
      }}
      // Not after text was selected from the inside to the outside.
      onPointerDown={(event) => {
        pressedOutside.current = isOutside(event);
      }}
      onClick={(event) => {
        if (pressedOutside.current && isOutside(event)) close();
      }}
    >
      <header>
        <h2 id={id}>{title}</h2>
        <button type="button" className="plain" onClick={close}>
          <X />
          <span className="visually-hidden">Close</span>
        </button>
      </header>
      {children}
    </dialog>
  );
}

interface Pointed {
  target: EventTarget;
  currentTarget: Element;
  clientX: number;
  clientY: number;
}

/** What is around a dialog belongs to it, too, but for its place. */
function isOutside({ target, currentTarget, clientX, clientY }: Pointed) {
  if (target !== currentTarget) return false;
  const { left, right, top, bottom } = currentTarget.getBoundingClientRect();
  return clientX < left || clientX > right || clientY < top || clientY > bottom;
}

/** Below what opened it, or above if there is more room. overlay.css. */
function putBeside(dialog: HTMLElement, opener: DOMRect) {
  const { width, height } = dialog.getBoundingClientRect();
  const below = innerHeight - opener.bottom - margin;
  const top =
    below >= height || below >= opener.top
      ? opener.bottom + margin / 2
      : opener.top - height - margin / 2;
  const within = (at: number, room: number) =>
    `${Math.max(Math.min(at, room - margin), margin)}px`;
  dialog.style.setProperty("--left", within(opener.left, innerWidth - width));
  dialog.style.setProperty("--top", within(top, innerHeight - height));
}

/**
 * A keyboard on the screen covers the bottom of the page without telling it.
 * The style sheet knows by these how much of it is left.
 */
function followKeyboard(dialog: HTMLElement | null) {
  const view = window.visualViewport;
  if (!view || dialog === null) return;
  const follow = () => {
    // Somebody looks closer at a part.
    if (view.scale > 1) return;
    const covered = innerHeight - view.height - view.offsetTop;
    dialog.style.setProperty("--covered", `${Math.max(covered, 0)}px`);
    dialog.style.setProperty("--visible", `${view.height}px`);
  };
  follow();
  view.addEventListener("resize", follow);
  view.addEventListener("scroll", follow);
  return () => {
    view.removeEventListener("resize", follow);
    view.removeEventListener("scroll", follow);
  };
}
