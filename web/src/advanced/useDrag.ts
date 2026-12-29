import {
  type PointerEvent,
  type RefObject,
  useEffect,
  useRef,
  useState,
} from "react";

import type { ColumnLayout } from "../pagedata.gen";
import { type Change, put, type Side } from "./layout";

/** How far the pointer has to go before a column moves. */
const threshold = 6;
/** How near the edge the columns scroll by themselves, and how fast. */
const edge = 48;
const pace = 14;

interface Target {
  id: string;
  side: Side;
}

interface Box {
  id: string;
  rect: Pick<DOMRect, "left" | "right" | "top" | "bottom">;
}

/**
 * Finds where a column would go. In the middle of a place it is stacked, and
 * near its sides it gets a place of its own. places has the columns of each.
 */
export function targetAt(
  x: number,
  y: number,
  places: Box[][],
  fits: (target: Target) => boolean,
): Target | null {
  const distance = ({ rect }: Box) =>
    Math.max(rect.left - x, x - rect.right, 0);
  const nearest = places
    .filter((place) => place.length > 0)
    .sort((a, b) => distance(a[0] as Box) - distance(b[0] as Box))[0];
  const first = nearest?.[0];
  if (nearest === undefined || first === undefined) return null;
  const { left, right } = first.rect;
  const part = (x - left) / (right - left);
  const beside: Target = { id: first.id, side: part < 0.5 ? "left" : "right" };
  if (part >= 0.25 && part <= 0.75) {
    const box = nearest.find(({ rect }) => y < rect.bottom) ?? nearest.at(-1);
    if (box) {
      const { top, bottom } = box.rect;
      const side = y < (top + bottom) / 2 ? "above" : "below";
      const target: Target = { id: box.id, side };
      if (fits(target)) return target;
      if (nearest.length > 1) return null;
    }
  }
  return fits(beside) ? beside : null;
}

/** Moves columns with the pointer, whatever kind it is. */
export function useDrag(
  strip: RefObject<HTMLElement | null>,
  layout: ColumnLayout,
  drop: (change: Change, id: string) => void,
) {
  const [state, setState] = useState<{ id: string; target: Target | null }>();
  const latest = useRef({ layout, drop });
  useEffect(() => {
    latest.current = { layout, drop };
  });
  const stop = useRef(() => {});
  useEffect(() => () => stop.current(), []);

  function grab(down: PointerEvent<HTMLElement>, id: string) {
    if (down.button !== 0) return;
    stop.current();
    const handle = down.currentTarget;
    const { pointerId } = down;
    handle.setPointerCapture(pointerId);
    let at = { x: down.clientX, y: down.clientY };
    const from = at;
    let moves = false;
    let target: Target | null = null;
    let frame = 0;

    function look() {
      const places = Array.from(
        strip.current?.querySelectorAll(".place") ?? [],
        (place) =>
          Array.from(
            place.querySelectorAll<HTMLElement>("[data-column]"),
            (element): Box => ({
              id: element.dataset.column ?? "",
              rect: element.getBoundingClientRect(),
            }),
          ),
      );
      const { layout } = latest.current;
      const found = targetAt(at.x, at.y, places, (target) => {
        return put(id, target.side, target.id)(layout) !== layout;
      });
      if (found?.id === target?.id && found?.side === target?.side) return;
      target = found;
      setState({ id, target });
    }
    function scroll() {
      frame = requestAnimationFrame(scroll);
      const { current } = strip;
      if (current === null) return;
      const { left, right } = current.getBoundingClientRect();
      const by = at.x < left + edge ? -pace : at.x > right - edge ? pace : 0;
      if (by === 0) return;
      current.scrollBy(by, 0);
      look();
    }
    const events = new AbortController();
    const { signal } = events;
    stop.current = () => {
      events.abort();
      cancelAnimationFrame(frame);
      stop.current = () => {};
      setState(undefined);
    };
    handle.addEventListener(
      "pointermove",
      (event: globalThis.PointerEvent) => {
        at = { x: event.clientX, y: event.clientY };
        if (!moves) {
          if (Math.hypot(at.x - from.x, at.y - from.y) < threshold) return;
          moves = true;
          setState({ id, target: null });
          frame = requestAnimationFrame(scroll);
        }
        look();
      },
      { signal },
    );
    handle.addEventListener(
      "pointerup",
      () => {
        stop.current();
        if (target) {
          latest.current.drop(put(id, target.side, target.id), id);
        }
      },
      { signal },
    );
    handle.addEventListener("pointercancel", () => stop.current(), { signal });
    addEventListener(
      "keydown",
      (event) => {
        if (event.key !== "Escape") return;
        event.preventDefault();
        stop.current();
      },
      { signal, capture: true },
    );
  }

  const markOf = (id: string): Side | "moving" | null => {
    if (state === undefined) return null;
    if (state.id === id) return "moving";
    return state.target?.id === id ? state.target.side : null;
  };
  return { grab, markOf };
}
