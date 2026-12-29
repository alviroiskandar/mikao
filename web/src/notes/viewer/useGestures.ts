import { type PointerEvent, type RefObject, useRef, useState } from "react";

import {
  closer,
  type Frame,
  goesOn,
  movedBy,
  type Point,
  type View,
  whole,
  zoomed,
} from "./zoom";

/** How far a finger moves by accident. */
const slop = 8;
/** The controls of a video are this high, or lower. */
const controls = 80;
/** The second tap of a double one comes within so many milliseconds. */
const doubleTap = 350;

interface Options {
  /** Whether there is something at this side. */
  has: (by: -1 | 1) => boolean;
  /** Shows what is at this side. */
  go: (by: -1 | 1) => void;
  /** Null for what cannot be zoomed. */
  frame: Frame | null;
  /** How the photo shows now. */
  view: RefObject<View>;
  change: (view: View) => void;
}

/** The fingers, or the mouse, when they began with what they do now. */
interface Start {
  points: Point[];
  time: number;
  view: View;
  /** Of one finger, this shows after some pixels. */
  does: "swipe" | "pan" | "pinch" | "nothing" | null;
}

/** Whether the pointer uses the controls of a video. */
function isAtControls({ target, pointerType, clientY }: PointerEvent) {
  if (!(target instanceof HTMLVideoElement)) return false;
  return (
    pointerType === "mouse" ||
    clientY > target.getBoundingClientRect().bottom - controls
  );
}

/** A place on the screen, from the middle of an element on. */
export function placeIn(
  element: Element,
  { clientX, clientY }: { clientX: number; clientY: number },
): Point {
  const { left, top, width, height } = element.getBoundingClientRect();
  return { x: clientX - left - width / 2, y: clientY - top - height / 2 };
}

const middle = ([a, b]: Point[]): Point =>
  a && b ? { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 } : (a ?? whole);
const distance = ([a, b]: Point[]) =>
  a && b ? Math.max(Math.hypot(a.x - b.x, a.y - b.y), 1) : 1;

/** Follows the fingers and the mouse on the area where the files show. */
export function useGestures({ has, go, frame, view, change }: Options) {
  /** How far the files are moved to the next one, or null. */
  const [moved, setMoved] = useState<number | null>(null);
  /** Whether the photo follows the fingers. */
  const [held, setHeld] = useState(false);
  const pointers = useRef(new Map<number, Point>());
  const start = useRef<Start>(null);
  const lastTap = useRef<{ time: number; at: Point }>(null);
  const wasGesture = useRef(false);

  function begin(time: number, does: Start["does"]) {
    const points = [...pointers.current.values()];
    const isDown = points.length > 0;
    start.current = isDown ? { points, time, view: view.current, does } : null;
    setMoved(null);
    setHeld(isDown && (does === "pan" || does === "pinch"));
  }

  /** What one finger does that has gone this way. */
  function meaning({ x, y }: Point): Start["does"] {
    const by = x < 0 ? 1 : -1;
    const isSideways = Math.abs(x) > Math.abs(y);
    if (frame === null || view.current.scale === 1) {
      return isSideways ? "swipe" : "nothing";
    }
    return isSideways && !goesOn(view.current, by, frame) ? "swipe" : "pan";
  }

  /** A second tap near the first one zooms in there, or out again. */
  function tap(at: Point, time: number) {
    const last = lastTap.current;
    const isSecond =
      last !== null &&
      time - last.time < doubleTap &&
      Math.hypot(at.x - last.at.x, at.y - last.at.y) < 4 * slop;
    lastTap.current = isSecond ? null : { time, at };
    if (!isSecond || frame === null) return;
    // Its click may be beside the photo once that is smaller again.
    wasGesture.current = true;
    const now = view.current;
    change(now.scale > 1 ? whole : zoomed(now, closer(frame), frame, at));
  }

  function end(event: PointerEvent<HTMLElement>) {
    if (!pointers.current.delete(event.pointerId)) return;
    // The finger that is left goes on to move the photo.
    const isZoomed = view.current.scale > 1;
    begin(event.timeStamp, isZoomed ? "pan" : "nothing");
  }

  return {
    moved,
    held,
    /** Whether a click is only the end of a gesture. */
    isGesture: () => wasGesture.current,
    handlers: {
      onPointerDown(event: PointerEvent<HTMLElement>) {
        const { size } = pointers.current;
        if (size === 0) wasGesture.current = false;
        if (size > 1 || event.button !== 0 || isAtControls(event)) return;
        const { currentTarget, pointerId, timeStamp } = event;
        pointers.current.set(pointerId, placeIn(currentTarget, event));
        if (size === 0) return begin(timeStamp, null);
        wasGesture.current = true;
        lastTap.current = null;
        currentTarget.setPointerCapture(pointerId);
        begin(timeStamp, frame ? "pinch" : "nothing");
      },
      onPointerMove(event: PointerEvent<HTMLElement>) {
        const { currentTarget, pointerId } = event;
        if (!pointers.current.has(pointerId)) return;
        // The button was released outside, before it was a gesture.
        if (event.buttons === 0) return end(event);
        pointers.current.set(pointerId, placeIn(currentTarget, event));
        const from = start.current;
        if (from === null) return;
        const points = [...pointers.current.values()];
        const [was, is] = [middle(from.points), middle(points)];
        const by = { x: is.x - was.x, y: is.y - was.y };
        if (from.does === null) {
          if (Math.hypot(by.x, by.y) < slop) return;
          from.does = meaning(by);
          setHeld(from.does === "pan");
          wasGesture.current = true;
          lastTap.current = null;
          currentTarget.setPointerCapture(pointerId);
        }
        if (from.does === "swipe") {
          // Where nothing follows, it gives way only a little.
          setMoved(has(by.x < 0 ? 1 : -1) ? by.x : by.x / 4);
        } else if (from.does === "pan" && frame) {
          change(movedBy(from.view, by, frame));
        } else if (from.does === "pinch" && frame) {
          const ratio = distance(points) / distance(from.points);
          const scale = from.view.scale * ratio;
          change(zoomed(from.view, scale, frame, was, is));
        }
      },
      onPointerUp(event: PointerEvent<HTMLElement>) {
        const from = start.current;
        const { currentTarget, pointerId, target, timeStamp } = event;
        if (!from || !pointers.current.has(pointerId)) return;
        const at = placeIn(currentTarget, event);
        const x = at.x - middle(from.points).x;
        end(event);
        if (
          from.does === null &&
          target instanceof Element &&
          target.closest(".viewer-picture")
        ) {
          tap(at, timeStamp);
        }
        if (from.does !== "swipe") return;
        const isFast =
          Math.abs(x) > 30 && Math.abs(x) / (timeStamp - from.time) > 0.4;
        const isFar = Math.abs(x) > currentTarget.clientWidth / 4;
        const by = x < 0 ? 1 : -1;
        if ((isFar || isFast) && has(by)) go(by);
      },
      onPointerCancel: end,
    },
  };
}
