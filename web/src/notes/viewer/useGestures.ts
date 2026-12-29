import { type PointerEvent, useRef, useState } from "react";

/** How far a finger moves by accident. */
const slop = 8;
/** The controls of a video are this high, or lower. */
const controls = 80;

interface Options {
  /** Whether there is something at this side. */
  has: (by: -1 | 1) => boolean;
  /** Shows what is at this side. */
  go: (by: -1 | 1) => void;
}

/** One finger, or the mouse, from its start on. */
interface Start {
  id: number;
  x: number;
  y: number;
  time: number;
  /** What it does, which shows after some pixels. */
  does: "swipe" | "nothing" | null;
}

/** Whether the pointer uses the controls of a video. */
function isAtControls({ target, pointerType, clientY }: PointerEvent) {
  if (!(target instanceof HTMLVideoElement)) return false;
  return (
    pointerType === "mouse" ||
    clientY > target.getBoundingClientRect().bottom - controls
  );
}

/** Follows the fingers and the mouse on the area where the files show. */
export function useGestures({ has, go }: Options) {
  /** How far the files are moved, or null if nothing moves them. */
  const [moved, setMoved] = useState<number | null>(null);
  const start = useRef<Start>(null);
  const wasGesture = useRef(false);

  function end() {
    start.current = null;
    setMoved(null);
  }

  return {
    moved,
    /** Whether a click is only the end of a gesture. */
    isGesture: () => wasGesture.current,
    handlers: {
      onPointerDown(event: PointerEvent<HTMLElement>) {
        if (start.current !== null) return;
        wasGesture.current = false;
        if (event.button !== 0 || isAtControls(event)) return;
        start.current = {
          id: event.pointerId,
          x: event.clientX,
          y: event.clientY,
          time: event.timeStamp,
          does: null,
        };
      },
      onPointerMove(event: PointerEvent<HTMLElement>) {
        const from = start.current;
        if (from?.id !== event.pointerId) return;
        // The button was released outside, before it was a gesture.
        if (event.buttons === 0) return end();
        const x = event.clientX - from.x;
        const y = event.clientY - from.y;
        if (from.does === null) {
          if (Math.hypot(x, y) < slop) return;
          from.does = Math.abs(x) > Math.abs(y) ? "swipe" : "nothing";
          wasGesture.current = true;
          event.currentTarget.setPointerCapture(event.pointerId);
        }
        if (from.does !== "swipe") return;
        // Where nothing follows, it gives way only a little.
        setMoved(has(x < 0 ? 1 : -1) ? x : x / 4);
      },
      onPointerUp(event: PointerEvent<HTMLElement>) {
        const from = start.current;
        if (from?.id !== event.pointerId) return;
        end();
        if (from.does !== "swipe") return;
        const x = event.clientX - from.x;
        const isFast =
          Math.abs(x) > 30 && Math.abs(x) / (event.timeStamp - from.time) > 0.4;
        const by = x < 0 ? 1 : -1;
        const isFar = Math.abs(x) > event.currentTarget.clientWidth / 4;
        if ((isFar || isFast) && has(by)) go(by);
      },
      onPointerCancel(event: PointerEvent<HTMLElement>) {
        if (start.current?.id === event.pointerId) end();
      },
    },
  };
}
