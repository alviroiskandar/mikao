import { Crop } from "lucide-react";
import {
  type KeyboardEvent,
  type PointerEvent,
  useId,
  useRef,
  useState,
} from "react";

import {
  type Corner,
  corners,
  type Frame,
  fitted,
  moved,
  pixelsIn,
  resized,
} from "./frame";
import type { Picture } from "./picture";
import { Drawn } from "./Shown";
import type { Cut } from "./usePhotos";

interface Props {
  /** The whole photo. */
  picture: Picture;
  first: Cut | null;
  /** Whether a file stays on the server if no note has it. */
  keeps: boolean;
  cancel: () => void;
  crop: (cut: Cut) => void;
}

const shapes = [
  ["Free", 0],
  ["Square", 1],
  ["4:3", 4 / 3],
  ["16:9", 16 / 9],
] as const;

const arrows: Record<string, [x: number, y: number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

/** Chooses a part of a photo, with a mouse, a finger or the arrow keys. */
export function CropView({ picture, first, keeps, cancel, crop }: Props) {
  const [ratio, setRatio] = useState(first?.ratio ?? 0);
  const [frame, setFrame] = useState<Frame>(first?.frame ?? fitted(0));
  const stage = useRef<HTMLDivElement>(null);
  const drag = useRef<{ x: number; y: number; frame: Frame } | null>(null);
  const hint = useId();
  /** The shape in fractions: a square is not one in those of a wide photo. */
  const shapeOf = (ratio: number) => (ratio * picture.height) / picture.width;

  const change = (from: Frame, corner: Corner | null, x: number, y: number) =>
    setFrame(
      corner ? resized(from, corner, x, y, shapeOf(ratio)) : moved(from, x, y),
    );

  /** Makes a button move the frame, or one of its corners. */
  const handle = (corner: Corner | null) => ({
    type: "button" as const,
    "aria-describedby": hint,
    onKeyDown: (event: KeyboardEvent) => {
      const arrow = arrows[event.key];
      if (!arrow) return;
      event.preventDefault();
      const step = event.shiftKey ? 0.1 : 0.01;
      change(frame, corner, arrow[0] * step, arrow[1] * step);
    },
    onPointerDown: (event: PointerEvent<HTMLButtonElement>) => {
      if (event.button !== 0 || !event.isPrimary) return;
      event.currentTarget.setPointerCapture?.(event.pointerId);
      drag.current = { x: event.clientX, y: event.clientY, frame };
    },
    onPointerMove: (event: PointerEvent) => {
      const box = stage.current?.getBoundingClientRect();
      const { current } = drag;
      if (!current || !box || !event.isPrimary) return;
      change(
        current.frame,
        corner,
        (event.clientX - current.x) / box.width,
        (event.clientY - current.y) / box.height,
      );
    },
    onPointerUp: () => {
      drag.current = null;
    },
    onPointerCancel: () => {
      drag.current = null;
    },
  });

  const { width, height } = pixelsIn(frame, picture, ratio);
  const isAll = width === picture.width && height === picture.height;
  const percent = (part: number) => `${part * 100}%`;
  const box = {
    left: percent(frame.x),
    top: percent(frame.y),
    width: percent(frame.width),
    height: percent(frame.height),
  };
  return (
    <div className="overlay-body crop">
      <div ref={stage} className="crop-stage">
        <Drawn picture={picture} />
        <div className="crop-frame" style={box}>
          <button
            // biome-ignore lint/a11y/noAutofocus: the reader has just asked for it
            autoFocus
            className="crop-move"
            aria-label="Frame"
            {...handle(null)}
          />
          {(Object.keys(corners) as Corner[]).map((corner) => (
            <button
              key={corner}
              className={`crop-corner ${corner}`}
              aria-label={corners[corner]}
              {...handle(corner)}
            />
          ))}
        </div>
      </div>
      <p id={hint} className="visually-hidden">
        The arrow keys move it, with the shift key in larger steps.
      </p>
      <p className="muted crop-size" role="status">
        {width} × {height} pixels
      </p>
      {/* biome-ignore lint/a11y/useSemanticElements: a fieldset has a border and a legend */}
      <div className="actions" role="group" aria-label="Shape">
        {shapes.map(([name, value]) => (
          <button
            key={name}
            type="button"
            aria-pressed={ratio === value}
            onClick={() => {
              setRatio(value);
              if (value > 0) setFrame(fitted(shapeOf(value)));
            }}
          >
            {name}
          </button>
        ))}
      </div>
      <p className="muted">
        {keeps
          ? "The whole photo stays in the drive of the account."
          : "The server deletes the whole photo after about a day."}
      </p>
      <div className="actions">
        <button type="button" onClick={cancel}>
          Cancel
        </button>
        <button
          type="button"
          className="main-button"
          disabled={isAll}
          onClick={() => crop({ frame, ratio })}
        >
          <Crop />
          Crop
        </button>
      </div>
    </div>
  );
}
