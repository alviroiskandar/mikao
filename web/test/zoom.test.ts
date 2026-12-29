import { expect, test } from "vitest";

import {
  closer,
  type Frame,
  fitted,
  frameOf,
  goesOn,
  limited,
  movedBy,
  type Point,
  resized,
  type View,
  whole,
  zoomed,
} from "../src/notes/viewer/zoom";

const size = (width: number, height: number) => ({ width, height });
/** A photo of 2400 by 1600 pixels that shows at 600 by 400. */
const frame = frameOf(size(2400, 1600), size(600, 800));

/** Which point of the photo, in its own pixels, is at a place. */
const under = ({ scale, x, y }: View, at: Point, { full }: Frame) => ({
  x: ((at.x - x) / scale) * full,
  y: ((at.y - y) / scale) * full,
});

test("a photo fits the area and is not enlarged", () => {
  expect(frame).toEqual({
    area: size(600, 800),
    photo: size(600, 400),
    full: 4,
  });
  expect(fitted(size(30, 20), size(600, 800))).toEqual(size(30, 20));
  expect(fitted(size(30, 20), size(600, 800), 5)).toEqual(size(150, 100));
  expect(fitted(size(100, 3200), size(600, 800))).toEqual(size(25, 800));
});

test("zooming has limits, also for files that lie about their size", () => {
  expect(zoomed(whole, 0.2, frame)).toEqual(whole);
  expect(zoomed(whole, 1000, frame).scale).toBe(8);
  expect(zoomed(whole, 1000, frameOf(size(30, 20), size(600, 800))).scale).toBe(
    4,
  );
  const absurd = frameOf(size(1e9, 1), size(600, 800));
  expect(zoomed(whole, 1e9, absurd).scale).toBe(200);
  expect(closer(frame)).toBe(4);
  expect(closer(frameOf(size(30, 20), size(600, 800)))).toBe(2);
});

test.each([
  { x: 0, y: 0 },
  { x: 120, y: -90 },
  { x: -300, y: 200 },
])("what is under the pointer at $x, $y stays there", (at) => {
  // Without room above and below, where the photo would stay in the middle.
  const frame = frameOf(size(2400, 1600), size(600, 400));
  let view = whole;
  const before = under(view, at, frame);
  for (const scale of [2.5, 4, 7, 5]) {
    view = zoomed(view, scale, frame, at);
    expect(view.scale).toBe(scale);
    expect(under(view, at, frame).x).toBeCloseTo(before.x);
    expect(under(view, at, frame).y).toBeCloseTo(before.y);
  }
});

test("two fingers take along what is between them", () => {
  const view = zoomed(whole, 4, frame);
  const from = { x: 50, y: 20 };
  const to = { x: 80, y: -30 };
  const after = zoomed(view, 5, frame, from, to);
  expect(under(after, to, frame).x).toBeCloseTo(under(view, from, frame).x);
  expect(under(after, to, frame).y).toBeCloseTo(under(view, from, frame).y);
});

test("a photo cannot leave the area", () => {
  // It is 1200 by 800 then, so that only its sides are outside.
  const view = zoomed(whole, 2, frame);
  expect(movedBy(view, { x: 9999, y: 50 }, frame)).toEqual({
    scale: 2,
    x: 300,
    y: 0,
  });
  expect(movedBy(view, { x: -9999, y: -50 }, frame).x).toBe(-300);
  expect(movedBy(whole, { x: 10, y: 10 }, frame)).toEqual(whole);
  // Zooming out at an edge brings it back to the middle.
  const edge = movedBy(view, { x: 9999, y: 0 }, frame);
  expect(zoomed(edge, 1, frame, { x: 200, y: 0 })).toEqual(whole);
});

test("the edges of a photo tell whether it goes on", () => {
  expect([goesOn(whole, -1, frame), goesOn(whole, 1, frame)]).toEqual([
    false,
    false,
  ]);
  const view = zoomed(whole, 2, frame);
  expect([goesOn(view, -1, frame), goesOn(view, 1, frame)]).toEqual([
    true,
    true,
  ]);
  const right = movedBy(view, { x: -9999, y: 0 }, frame);
  expect([goesOn(right, -1, frame), goesOn(right, 1, frame)]).toEqual([
    true,
    false,
  ]);
});

test("another size of the area keeps the part that shows", () => {
  const turned = frameOf(size(2400, 1600), size(800, 600));
  const view = zoomed(whole, 4, frame, { x: 100, y: 60 });
  const middle = { x: 0, y: 0 };
  const after = resized(view, frame, turned);
  expect(after.scale).toBe(4);
  expect(under(after, middle, turned).x).toBeCloseTo(
    under(view, middle, frame).x,
  );
  expect(under(after, middle, turned).y).toBeCloseTo(
    under(view, middle, frame).y,
  );
  expect(resized(whole, frame, turned)).toEqual(whole);
  // A corner stays in it, too.
  const corner = limited({ scale: 2, x: 300, y: 0 }, frame);
  expect(
    resized(corner, frame, frameOf(size(2400, 1600), size(300, 500))).x,
  ).toBe(150);
});
