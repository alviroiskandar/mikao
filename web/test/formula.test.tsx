// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";

test("a browser loads what reads LaTeX with the first formula", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  // Without what test/setup.ts provides.
  vi.resetModules();
  const { Formula, loadLatex } = await import("../src/notes/Formula");
  document.body.innerHTML = "<div></div>";
  const place = document.body.firstElementChild as Element;
  const root = createRoot(place);
  act(() =>
    root.render(
      <Formula source="x" block={false}>
        source
      </Formula>,
    ),
  );
  expect(place.textContent).toBe("source");
  await act(() => loadLatex());
  expect(place.querySelector("math mi")?.textContent).toBe("x");
  act(() => root.unmount());
});
