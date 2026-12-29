// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";

import { noteWith, refTo } from "../samples/notes";
import { changed, NoteChanges, useReportNote } from "../src/notes/changes";
import { ChangedNotes, isNewer, noteAnswer } from "../src/notes/memory";
import { NoteItem } from "../src/notes/NoteItem";
import type { Note } from "../src/pagedata.gen";

const original = noteWith({ id: "n1", text: "before" });
const renote = noteWith({ id: "n2", renote: refTo(original) });
const reply = noteWith({ id: "n3", text: "reply", reply: refTo(original) });

let report: ReturnType<typeof useReportNote> = () => {};
function Reporter() {
  report = useReportNote();
  return null;
}

/** A change that is newer than the notes of these tests. */
const to = (id: string, note: Note | null) =>
  new Map([[id, { note, until: performance.now() }]]);

test("a change shows wherever the note is", () => {
  const changes = to("n1", { ...original, text: "after" });
  expect(changed(original, changes)?.text).toBe("after");
  expect(changed(renote, changes)?.renote?.note?.text).toBe("after");
  expect(changed(reply, changes)?.reply?.note?.text).toBe("after");
  expect(changed(reply, changes)?.text).toBe("reply");
});

test("a deleted note is gone wherever it was", () => {
  const changes = to("n1", null);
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
  expect(changed(quote, to("n4", now))).toEqual({
    ...quote,
    text: "edited",
  });
});

test("a post that was read again stays covered or blurred as it is", () => {
  const file = {
    id: "f1",
    name: "a.png",
    type: "image/png",
    size: 0,
    url: "",
    thumbnailUrl: "",
    description: "",
    sensitive: true,
    width: 0,
    height: 0,
  };
  const post = noteWith({
    id: "9",
    content: [],
    filtered: { by: ["Spoilers"], hidden: false },
    files: [file],
  });
  const { filtered: _, ...open } = post;
  const seen = { ...file, sensitive: false };
  const now = { ...open, repliesCount: 3, files: [seen] };
  expect(changed(post, to("9", now))).toEqual({ ...post, repliesCount: 3 });
  const edited = { ...now, editedAt: "2026-12-30T00:00:00Z" };
  expect(changed(post, to("9", edited))).toEqual({
    ...edited,
    filtered: post.filtered,
  });
  // Elsewhere nothing depends on the place.
  const note = { ...original, files: [file] };
  expect(changed(note, to("n1", { ...note, files: [seen] }))?.files).toEqual([
    seen,
  ]);
});

test("notes show a change unless they were asked for later", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  document.body.innerHTML = "<div></div>";
  const container = document.body.firstElementChild as Element;
  const root = createRoot(container);
  const show = (first: Note, second: Note) =>
    act(async () =>
      root.render(
        <NoteChanges>
          <Reporter />
          <NoteItem note={first} />
          <NoteItem note={second} />
        </NoteChanges>,
      ),
    );
  const count = (text: string) =>
    (container.textContent ?? "").split(text).length - 1;
  await show(original, renote);
  expect(count("before")).toBe(2);
  await act(async () => report("n1", { ...original, text: "after" }));
  expect(count("after")).toBe(2);
  // So does another page that was asked for before.
  const [older, later] = [structuredClone(original), structuredClone(renote)];
  noteAnswer([older], performance.now());
  noteAnswer({ items: [later] }, performance.now() + 60_000);
  await show(older, later);
  expect(count("after")).toBe(1);
  expect(count("before")).toBe(1);
  // What is deleted does not come back.
  await act(async () => report("n1", null));
  expect(count("It was deleted.")).toBe(1);
  expect(count("before")).toBe(0);
  await act(async () => root.unmount());
});

test("a change that takes long is newer than what was asked for meanwhile", () => {
  vi.useFakeTimers();
  const notes = new ChangedNotes();
  const change = () => {
    const found = notes.all().get("n1");
    if (found === undefined) throw new Error("no change");
    return found;
  };
  notes.report("n1", { ...original, text: "after" });
  vi.advanceTimersByTime(5_000);
  // The server may have answered this before it has changed the note.
  const meanwhile = structuredClone(original);
  noteAnswer(meanwhile, performance.now());
  expect(isNewer(change(), meanwhile)).toBe(false);
  vi.advanceTimersByTime(5_000);
  notes.settle("n1");
  expect(isNewer(change(), meanwhile)).toBe(true);
  vi.advanceTimersByTime(1);
  const later = structuredClone(original);
  noteAnswer(later, performance.now());
  expect(isNewer(change(), later)).toBe(false);
  vi.useRealTimers();
});

test("only so many changes are kept", () => {
  const notes = new ChangedNotes();
  for (let i = 0; i < 600; i++) notes.report(`n${i}`, original);
  expect(notes.all().size).toBe(500);
  expect(notes.all().has("n99")).toBe(false);
  notes.clear();
  expect(notes.all().size).toBe(0);
});
