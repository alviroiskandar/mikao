// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { viewable } from "../src/notes/files";
import { Media } from "../src/notes/Media";
import type { NoteFile } from "../src/pagedata.gen";

const file = (id: string, changes: Partial<NoteFile> = {}): NoteFile => ({
  id,
  name: `${id}.png`,
  type: "image/png",
  size: 1,
  url: `https://media.example/${id}.png`,
  thumbnailUrl: `https://media.example/${id}-small.png`,
  description: `About ${id}`,
  sensitive: false,
  width: 300,
  height: 200,
  ...changes,
});
const film = (id: string, changes: Partial<NoteFile> = {}) =>
  file(id, {
    type: "video/webm",
    url: `https://media.example/${id}`,
    ...changes,
  });

let root: Root;
const play = vi.fn(async () => {});

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(private tell: () => void) {}
      observe() {
        this.tell();
      }
      disconnect() {}
    },
  );
  // jsdom has neither dialogs nor videos.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    if (!this.open) return;
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
  HTMLMediaElement.prototype.pause = vi.fn();
  HTMLMediaElement.prototype.play = play;
  document.body.innerHTML = "<div></div>";
  root = createRoot(document.body.firstElementChild as Element);
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
  play.mockClear();
});

const show = (...files: NoteFile[]) =>
  act(async () => root.render(<Media files={files} />));
const viewer = () => document.querySelector("dialog");
const status = () => viewer()?.querySelector("[role=status]")?.textContent;
const press = (key: string, init: KeyboardEventInit = {}) =>
  act(async () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key, ...init }));
  });
const loaded = () =>
  [...(viewer()?.querySelectorAll("img, video") ?? [])].map(
    (element) => (element as HTMLImageElement).src,
  );
/** Clicks what matches, and waits for the viewer to be loaded. */
async function click(selector: string, init: MouseEventInit = {}) {
  const element = document.querySelector(selector);
  if (element === null) throw new Error(`no ${selector}`);
  const event = new MouseEvent("click", {
    bubbles: true,
    cancelable: true,
    ...init,
  });
  await act(async () => {
    element.dispatchEvent(event);
    await vi.dynamicImportSettled();
  });
  return event;
}

test("without the script, pictures are links to the originals", () => {
  const html = renderToString(<Media files={[file("a"), film("b")]} />);
  expect(html).toContain('href="https://media.example/a.png"');
  expect(html).toContain('href="https://media.example/b"');
  expect(html).not.toMatch(/haspopup|film-opener|<dialog/);
});

test("clicks that open a tab are left to the browser", async () => {
  await show(file("a"));
  for (const key of ["ctrlKey", "metaKey", "shiftKey", "altKey"]) {
    const event = await click("a.image", { [key]: true });
    expect(event.defaultPrevented).toBe(false);
    expect(viewer()).toBeNull();
  }
  expect((await click("a.image")).defaultPrevented).toBe(true);
  expect(viewer()?.open).toBe(true);
});

test("the viewer has the images and videos in the order of the page", () => {
  const files = [
    film("v"),
    file("a"),
    file("song", { type: "audio/ogg" }),
    // No copy on the account's server.
    file("far", { type: "application/octet-stream", thumbnailUrl: "" }),
    file("bad", { url: "javascript:alert(1)" }),
    file("b"),
  ];
  expect(viewable(files).map(({ id }) => id)).toEqual(["a", "b", "v"]);
});

test("only the shown one and its neighbours are there", async () => {
  await show(...["a", "b", "c", "d", "e"].map((id) => file(id)));
  await click("a.image");
  const both = (id: string) => [
    `https://media.example/${id}-small.png`,
    `https://media.example/${id}.png`,
  ];
  expect(loaded()).toEqual([both("a"), both("b")].flat());
  expect(status()).toBe("Image 1 of 5. About a");
  await press("ArrowRight");
  expect(loaded()).toEqual([both("a"), both("b"), both("c")].flat());
  expect(status()).toBe("Image 2 of 5. About b");
  await press("End");
  expect(status()).toBe("Image 5 of 5. About e");
  await press("ArrowRight");
  expect(status()).toBe("Image 5 of 5. About e");
  await press("Home");
  expect(status()).toBe("Image 1 of 5. About a");
  await press("ArrowRight", { altKey: true });
  expect(status()).toBe("Image 1 of 5. About a");
});

test("a sensitive file stays covered here and in the page", async () => {
  await show(file("a"), file("b", { sensitive: true }), film("c"));
  await click("a.image");
  expect(document.body.innerHTML).not.toMatch(/b\.png|b-small|About b/);
  await press("ArrowRight");
  expect(status()).toBe("Image 2 of 3. It is marked as sensitive and covered.");
  expect(document.body.innerHTML).not.toMatch(/b\.png|b-small|About b/);
  expect(viewer()?.querySelector(".viewer-bar a")).toBeNull();

  await click("dialog .sensitive");
  expect(status()).toBe("Image 2 of 3. About b");
  expect(loaded()).toContain("https://media.example/b.png");
  expect(document.querySelectorAll(".media .sensitive")).toHaveLength(0);
  await click("dialog .viewer-about button");
  expect(document.querySelectorAll(".sensitive")).toHaveLength(2);
  expect(document.body.innerHTML).not.toMatch(/b\.png|b-small|About b/);
});

test("the preview shows until the image has come, or if it fails", async () => {
  await show(file("a"), file("b", { type: "image/tiff" }));
  await click("a.image");
  const slide = () => viewer()?.querySelector(".viewer-slide:not([inert])");
  expect(slide()?.textContent).toBe("Loading...");
  const [preview, full] = slide()?.querySelectorAll("img") ?? [];
  expect(preview?.alt).toBe("");
  expect(full?.alt).toBe("About a");
  await act(async () => full?.dispatchEvent(new Event("error")));
  expect(status()).toBe("Image 1 of 2. About a. It could not be loaded.");
  expect(slide()?.textContent).toContain("could not be loaded");
  expect(slide()?.querySelector("img")?.src).toContain("a-small.png");
  expect(slide()?.querySelector("img")?.alt).toBe("About a");
  expect(slide()?.querySelector("a")?.href).toBe("https://media.example/a.png");

  // What no browser can show is not loaded.
  await press("ArrowRight");
  expect(slide()?.textContent).toContain("Browsers cannot show this image");
  expect(loaded()).not.toContain("https://media.example/b.png");
  await act(async () =>
    slide()?.querySelector("img")?.dispatchEvent(new Event("error")),
  );
  expect(slide()?.querySelector("img")).toBeNull();
});

test("a video goes on in the viewer only if it was playing", async () => {
  await show(film("a"), film("b"));
  const [first, second] = document.querySelectorAll("video");
  if (!first || !second) throw new Error("no videos");
  first.currentTime = 3;
  first.muted = true;
  await click("figure .film-opener");
  const shown = () =>
    viewer()?.querySelector(".viewer-slide:not([inert]) video") as
      | HTMLVideoElement
      | undefined;
  expect(shown()?.currentTime).toBe(3);
  expect(shown()?.muted).toBe(true);
  expect(shown()?.preload).toBe("metadata");
  expect(
    viewer()?.querySelector<HTMLVideoElement>("[inert] video")?.preload,
  ).toBe("none");
  expect(play).not.toHaveBeenCalled();

  (shown() as HTMLVideoElement).currentTime = 5;
  await act(async () => viewer()?.close());
  expect(viewer()).toBeNull();
  expect(first.currentTime).toBe(5);
  expect(document.activeElement).toBe(document.querySelector("figure a"));

  vi.spyOn(first, "paused", "get").mockReturnValue(false);
  await act(async () => first.dispatchEvent(new Event("play")));
  // Its clicks are now for its controls.
  expect(document.querySelectorAll(".film-opener")).toHaveLength(1);
  await click("figure a");
  expect(first.pause).toHaveBeenCalled();
  expect(play).toHaveBeenCalledOnce();
});

test("closing the viewer leaves open what it is in", async () => {
  const closed = vi.fn();
  await act(async () =>
    root.render(
      <dialog onCancel={closed} onClose={closed}>
        <Media files={[file("a")]} />
      </dialog>,
    ),
  );
  await click("a.image");
  // As the escape key does.
  const inner = document.querySelector<HTMLDialogElement>("dialog dialog");
  await act(async () => {
    inner?.dispatchEvent(new Event("cancel", { cancelable: true }));
    inner?.close();
  });
  expect(document.querySelectorAll("dialog")).toHaveLength(1);
  expect(closed).not.toHaveBeenCalled();
});

test("a note that changes does not close the viewer", async () => {
  await show(file("a"), file("b"), file("c"));
  await click("a.image");
  await press("End");
  await show(file("b"), file("c"));
  expect(status()).toBe("Image 2 of 2. About c");
  await show(file("b"));
  expect(status()).toBe("Image. About b");
  await show();
  expect(viewer()).toBeNull();
});
