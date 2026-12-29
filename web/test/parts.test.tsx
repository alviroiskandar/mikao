// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { seenAfter, whenSeen } from "../src/notifications/seen";
import { currentPosition, isNeeded, restorePosition } from "../src/position";
import { forgetUnsent, mayLeave, PartContext, useUnsent } from "../src/unsent";

// What a part of a page has of its own, such as a column that scrolls.

let onScreen: (is: boolean) => void;

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.useFakeTimers();
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(tell: (entries: { isIntersecting: boolean }[]) => void) {
        onScreen = (isIntersecting) => tell([{ isIntersecting }]);
      }
      observe() {}
      disconnect() {}
    },
  );
  document.body.innerHTML = "<div id=column><p>Hello</p></div>";
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  forgetUnsent();
});

const column = () => document.getElementById("column") as HTMLElement;

test("what is in a column is seen once the reader does something there", () => {
  const seen = vi.fn();
  whenSeen(column().firstElementChild as Element, seen, column());
  onScreen(true);
  vi.advanceTimersByTime(10 * seenAfter);
  document.body.dispatchEvent(new Event("pointerdown", { bubbles: true }));
  column().dispatchEvent(new Event("scroll"));
  vi.advanceTimersByTime(10 * seenAfter);
  expect(seen).not.toHaveBeenCalled();
  column().firstElementChild?.dispatchEvent(
    new Event("wheel", { bubbles: true }),
  );
  vi.advanceTimersByTime(seenAfter - 1);
  expect(seen).not.toHaveBeenCalled();
  vi.advanceTimersByTime(1);
  expect(seen).toHaveBeenCalledOnce();
});

test("doing something does not help if the newest is not on the screen", () => {
  const seen = vi.fn();
  whenSeen(column().firstElementChild as Element, seen, column());
  column().dispatchEvent(new Event("keydown"));
  vi.advanceTimersByTime(10 * seenAfter);
  expect(seen).not.toHaveBeenCalled();
  onScreen(true);
  vi.advanceTimersByTime(seenAfter);
  expect(seen).toHaveBeenCalledOnce();
});

test("positions in a column go by its own notes and edges", () => {
  // The same note can be in several columns.
  document.body.innerHTML =
    '<div><p data-anchor="n1"></p></div><div id="column"><p data-anchor="n1"></p><p data-anchor="n2"></p></div>';
  const place = (element: Element, top: number, height: number) => {
    element.getBoundingClientRect = () => new DOMRect(0, top, 300, height);
  };
  const [first, second] = column().children as unknown as [Element, Element];
  place(column(), 100, 400);
  place(first, 40, 50);
  place(second, 90, 300);
  expect(currentPosition(column())).toEqual({
    anchor: "n2",
    top: -10,
    scrolled: 0,
  });
  const scrollBy = vi.fn();
  column().scrollBy = scrollBy;
  place(second, 290, 300);
  restorePosition({ anchor: "n2", top: -10, scrolled: 0 }, column());
  expect(scrollBy).toHaveBeenCalledWith(0, 200);

  expect(isNeeded("n2", column())).toBe(true);
  place(second, 500, 300);
  expect(isNeeded("n2", column())).toBe(false);
  expect(isNeeded("n3", column())).toBe(false);
});

function Text() {
  useUnsent(true);
  return null;
}

test("one is asked only about what is unsent in the same part", async () => {
  const ask = vi.fn(() => false);
  vi.stubGlobal("confirm", ask);
  const [left, right] = [{}, {}];
  const root = createRoot(document.body);
  await act(async () =>
    root.render(
      <PartContext value={left}>
        <Text />
      </PartContext>,
    ),
  );
  expect(mayLeave(right)).toBe(true);
  expect(ask).not.toHaveBeenCalled();
  expect(mayLeave(left)).toBe(false);
  expect(mayLeave()).toBe(false);
  await act(async () => root.unmount());
  expect(mayLeave(left)).toBe(true);
  expect(mayLeave()).toBe(true);
});
