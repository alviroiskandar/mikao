import {
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { type Frame, limited, resized, type View, whole } from "./zoom";

/**
 * How the photo shows that is looked at. frame is null for whatever cannot
 * be zoomed, and id tells one file from the next.
 */
export function useZoom(id: string, frame: Frame | null) {
  const [view, setView] = useState(whole);
  const [spoken, setSpoken] = useState("");
  // Fingers and the wheel can be faster than the page is drawn.
  const latest = useRef(whole);
  const timer = useRef(0);
  const before = useRef({ id, frame });

  function change(next: View) {
    const { scale } = latest.current;
    latest.current = next;
    setView(next);
    if (next.scale === scale) return;
    // Once it stays, and not every step on the way.
    clearTimeout(timer.current);
    timer.current = window.setTimeout(
      () => setSpoken(`Zoom ${Math.round(next.scale * 100)}%`),
      400,
    );
  }

  useEffect(() => () => clearTimeout(timer.current), []);
  // Before it is drawn, also when the size of the photo becomes known.
  useLayoutEffect(() => {
    const last = before.current;
    before.current = { id, frame };
    if (last.id !== id) {
      // Another one, by the reader or as the note has changed.
      clearTimeout(timer.current);
      latest.current = whole;
      setView(whole);
      setSpoken("");
      return;
    }
    if (!frame || JSON.stringify(last.frame) === JSON.stringify(frame)) return;
    latest.current = last.frame
      ? resized(latest.current, last.frame, frame)
      : limited(latest.current, frame);
    setView(latest.current);
  }, [id, frame]);

  return { view, latest, change, spoken };
}

/** Turns of the wheel that follow each other so fast belong together. */
const sameTurn = 300;

/**
 * Calls back when the wheel turns over a photo, which then does not scroll or
 * zoom the page. React cannot prevent that. A turn that began there goes on
 * when the photo has become smaller and is no longer under the pointer.
 */
export function useWheel(
  area: RefObject<HTMLElement | null>,
  zoom: (factor: number, event: WheelEvent) => void,
) {
  const latest = useRef(zoom);
  useEffect(() => {
    latest.current = zoom;
  });
  useEffect(() => {
    const element = area.current;
    if (element === null) return;
    let last = Number.NEGATIVE_INFINITY;
    const turn = (event: WheelEvent) => {
      const { target, deltaMode, deltaX, deltaY, ctrlKey, timeStamp } = event;
      const isOver =
        target instanceof Element && target.closest(".viewer-picture") !== null;
      if (!isOver && timeStamp - last > sameTurn) return;
      last = timeStamp;
      event.preventDefault();
      if (Math.abs(deltaX) > Math.abs(deltaY)) return;
      // Pixels, lines or pages.
      const pixels = deltaY * ([1, 16, 400][deltaMode] ?? 1);
      // Browsers tell of two fingers on a touchpad as a wheel with Ctrl, in
      // small steps.
      latest.current(Math.exp(-pixels * (ctrlKey ? 0.01 : 0.0025)), event);
    };
    element.addEventListener("wheel", turn, { passive: false });
    return () => element.removeEventListener("wheel", turn);
  }, [area]);
}
