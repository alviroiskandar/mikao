import { type KeyboardEvent, type PointerEvent, useRef } from "react";

import { useReady } from "../Form";
import type { Column } from "../pagedata.gen";
import { type Change, fitWidth, limits, resize, setShare } from "./layout";

type Props = {
  column: Column;
  title: string;
  /** Changes the layout. What is only tried shows, but is not stored. */
  change: (change: Change) => void;
  tryOut: (change: Change | null) => void;
} & ({ kind: "width"; width: number } | { kind: "height"; below: Column });

/**
 * Stands between two columns and changes the size of the first one: by
 * dragging it, also by touch, or with the arrow keys.
 */
export function Divider(props: Props) {
  const { column, title, change, tryOut } = props;
  const { id } = column;
  const ready = useReady();
  const isWidth = props.kind === "width";
  const value = isWidth ? props.width : column.share;
  const step = isWidth ? limits.width.step : 1;
  const min = isWidth ? limits.width.min : 1;
  const max = isWidth ? limits.width.max : column.share + props.below.share - 1;
  const to = (value: number) =>
    isWidth ? resize(id, value) : setShare(id, value);

  // Where the pointer was at first, and how many pixels one unit has.
  const start = useRef<{ at: number; value: number; unit: number } | null>(
    null,
  );
  const last = useRef(value);

  function down(event: PointerEvent<HTMLElement>) {
    if (event.button !== 0 || !ready) return;
    const { currentTarget } = event;
    const before = currentTarget.previousElementSibling;
    const height = before?.getBoundingClientRect().height ?? 0;
    start.current = {
      at: isWidth ? event.clientX : event.clientY,
      value,
      unit: isWidth ? 1 : height / column.share || 1,
    };
    last.current = value;
    currentTarget.setPointerCapture(event.pointerId);
  }
  function move(event: PointerEvent<HTMLElement>) {
    if (start.current === null) return;
    const { at, value, unit } = start.current;
    const by = (isWidth ? event.clientX : event.clientY) - at;
    const now = isWidth
      ? fitWidth(value + by / unit)
      : Math.min(Math.max(Math.round(value + by / unit), min), max);
    if (now === last.current) return;
    last.current = now;
    tryOut(to(now));
  }
  function end(isDone: boolean) {
    if (start.current === null) return;
    start.current = null;
    tryOut(null);
    if (isDone) change(to(last.current));
  }
  function press(event: KeyboardEvent<HTMLElement>) {
    if (event.key === "Escape") {
      end(false);
      return;
    }
    const now = {
      [isWidth ? "ArrowLeft" : "ArrowUp"]: value - step,
      [isWidth ? "ArrowRight" : "ArrowDown"]: value + step,
      Home: min,
      End: max,
    }[event.key];
    if (now === undefined || !ready) return;
    event.preventDefault();
    change(to(now));
  }
  return (
    // biome-ignore lint/a11y/useSemanticElements: a rule cannot be moved
    <div
      role="separator"
      className={`divider of-${props.kind}`}
      tabIndex={0}
      aria-orientation={isWidth ? "vertical" : "horizontal"}
      aria-label={title}
      aria-valuenow={value}
      aria-valuemin={min}
      aria-valuemax={max}
      aria-valuetext={
        isWidth
          ? `${value} pixels`
          : `${value} of ${column.share + props.below.share} parts`
      }
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={() => end(true)}
      onPointerCancel={() => end(false)}
      onKeyDown={press}
    />
  );
}
