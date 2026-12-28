// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";

import { noteWith, refTo } from "../samples/notes";
import { changed, NoteChanges, useReportNote } from "../src/notes/changes";
import { NoteItem } from "../src/notes/NoteItem";
import type { Note, Page } from "../src/pagedata.gen";

const original = noteWith({ id: "n1", text: "before" });
const renote = noteWith({ id: "n2", renote: refTo(original) });
const reply = noteWith({ id: "n3", text: "reply", reply: refTo(original) });

let report: ReturnType<typeof useReportNote> = () => {};
function Reporter() {
  report = useReportNote();
  return null;
}

test("a change shows wherever the note is", () => {
  const changes = new Map([["n1", { ...original, text: "after" }]]);
  expect(changed(original, changes)?.text).toBe("after");
  expect(changed(renote, changes)?.renote?.note?.text).toBe("after");
  expect(changed(reply, changes)?.reply?.note?.text).toBe("after");
  expect(changed(reply, changes)?.text).toBe("reply");
});

test("a deleted note is gone wherever it was", () => {
  const changes = new Map([["n1", null]]);
  const gone = { id: "n1", deleted: true, note: null };
  expect(changed(original, changes)).toBeNull();
  expect(changed(renote, changes)?.renote).toEqual(gone);
  expect(changed(reply, changes)?.reply).toEqual(gone);
});

test("a change keeps what the note refers to", () => {
  const quote = noteWith({ id: "n4", text: "quote", renote: refTo(original) });
  const now: Note = {
    ...quote,
    text: "edited",
    renote: { id: "n1", deleted: false, note: null },
  };
  expect(changed(quote, new Map([["n4", now]]))).toEqual({
    ...quote,
    text: "edited",
  });
});

test("the page shows a change until it is loaded again", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  document.body.innerHTML = "<div></div>";
  const container = document.body.firstElementChild as Element;
  const root = createRoot(container);
  const show = (page: Page) =>
    act(async () =>
      root.render(
        <NoteChanges page={page}>
          <Reporter />
          <NoteItem note={original} />
          <NoteItem note={renote} />
        </NoteChanges>,
      ),
    );
  await show({ name: "front", data: {} });
  expect(container.textContent?.match(/before/g)).toHaveLength(2);
  await act(async () => {
    report("n1", { ...original, text: "after" });
    report("n2", null);
  });
  expect(container.textContent?.match(/after/g)).toHaveLength(1);
  expect(container.textContent).toContain("It was deleted.");
  await show({ name: "front", data: {} });
  expect(container.textContent?.match(/before/g)).toHaveLength(2);
  await act(async () => root.unmount());
});
