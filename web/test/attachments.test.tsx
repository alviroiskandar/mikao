// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { accountStorage } from "../src/accounts";
import type { Account, Composer, NoteFile, Page } from "../src/pagedata.gen";
import { accounts, limits, reader } from "./pages";
import {
  alice,
  answers,
  api,
  asked,
  click,
  field,
  find,
  has,
  json,
  open,
  setUp,
  tearDown,
  text,
  type,
} from "./writing";

/** A photo that stands still, up to where its pixels begin. */
const png = Uint8Array.from("\x89PNG\r\n\x1a\n\0\0\0\0IDAT", (character) =>
  character.charCodeAt(0),
);
const pngOf = (content: string) => new Blob([png, content]);
const contentOf = async (file: Blob) => (await file.text()).split("IDAT")[1];

const bob = accounts[1] as Account;
const closed = vi.fn();
/** What was drawn from, for each photo that was cropped. */
const drawn: string[] = [];
/** How many pixels a canvas of this browser can have. */
let largest = Number.POSITIVE_INFINITY;

/** Stands in for what jsdom lacks: it reads each file as 400 x 200 pixels. */
function readsPictures() {
  drawn.length = 0;
  largest = Number.POSITIVE_INFINITY;
  vi.stubGlobal("createImageBitmap", async (file: Blob) => ({
    ...{ width: 400, height: 200, close: closed },
    text: await contentOf(file),
  }));
  HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement) {
    const works = this.width * this.height <= largest;
    return {
      ...{ fillRect() {}, clearRect() {} },
      getImageData: () => ({
        data: works ? [200, 100, 10, 255] : [0, 0, 0, 0],
      }),
      drawImage: (from: { text: string }, ...at: number[]) => {
        if (at.length > 2) drawn.push(from.text);
      },
    };
  } as never;
  HTMLCanvasElement.prototype.toBlob = (done, type = "") =>
    done(new Blob([png, "part"], { type }));
}

/** Stands in for uploads. Each waits for an answer. */
class Upload {
  static all: Upload[] = [];
  upload: { onprogress?: (event: object) => void } = {};
  status = 0;
  responseText = "";
  url = "";
  file = new File([], "");
  aborted = false;
  onload = () => {};
  onabort = () => {};
  onloadend = () => {};
  open(_: string, url: string) {
    this.url = url;
  }
  setRequestHeader() {}
  send(file: File) {
    this.file = file;
    Upload.all.push(this);
  }
  abort() {
    this.aborted = true;
    this.onabort();
  }
  answer = (changes: Partial<NoteFile> = {}, status = 201) =>
    act(async () => {
      this.status = status;
      this.responseText = JSON.stringify(
        status < 300
          ? {
              ...{ id: `f${Upload.all.indexOf(this) + 1}`, type: "image/png" },
              ...{ name: this.file.name, size: 1, url: "", thumbnailUrl: "" },
              ...{ width: 0, height: 0, description: "", sensitive: false },
              ...changes,
            }
          : { error: { code: "drive_full", message: "It is full." } },
      );
      this.onload();
      this.onloadend();
    });
}
const upload = (n: number) => {
  const found = Upload.all[n - 1];
  if (!found) throw new Error(`no upload ${n}`);
  return found;
};

const compose = (changes: Partial<Composer> = {}): Page => ({
  name: "compose",
  data: {
    composer: {
      ...{ textLimit: 200, fileLimit: 1000, ...limits, target: null },
      ...changes,
    },
  },
});
const whole = () =>
  new File([pngOf("the whole")], "a.png", { type: "image/png" });
const attach = (...files: File[]) =>
  act(async () => {
    const input = field("Attach files");
    Object.defineProperty(input, "files", { value: files, configurable: true });
    input.dispatchEvent(new Event("change", { bubbles: true }));
    await quiet();
  });
/** Reading and writing a picture takes a few turns. */
const quiet = () => new Promise((done) => setTimeout(done, 30));
const crop = async () => {
  if (has("Edit a.png")) await click("Edit a.png");
  await click("Crop");
  await click("Crop");
  await act(quiet);
};
const button = "Post as alice@misskey.example";
const post = `POST ${api}/notes`;
const drafted = () =>
  JSON.parse(accountStorage(alice).get("draft") ?? "null")?.files?.[0];
const isOff = (name: string) => (find(name) as HTMLButtonElement).disabled;
/** Sends the form without its button, as a script or a browser could. */
const force = () =>
  act(async () =>
    document
      .querySelector("form.composer")
      ?.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })),
  );

beforeEach(() => {
  setUp();
  Upload.all = [];
  closed.mockClear();
  vi.stubGlobal("XMLHttpRequest", Upload);
  readsPictures();
});
afterEach(tearDown);

test("a photo shows and can be described before it has arrived", async () => {
  await open(compose());
  await attach(whole());
  expect(document.querySelectorAll(".thumbs canvas")).toHaveLength(1);
  const thumb = find("Edit a.png");
  await click("Edit a.png");
  await type("Alt text", "A sun");
  expect(isOff("Crop")).toBe(true);
  await upload(1).answer();
  // Nothing is lost by the arrival, and the focus can return.
  expect(field("Alt text").value).toBe("A sun");
  expect(find("Edit a.png")).toBe(thumb);
  expect(isOff("Crop")).toBe(false);
  await click("Close");
  expect(drafted()).toMatchObject({ description: "A sun", sensitive: false });
});

test("what the server says of a file it knows stays, unless it is changed", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer({ description: "of long ago", sensitive: true });
  expect(drafted()).toMatchObject({
    ...{ description: "of long ago", sensitive: true },
  });
});

test("a cropped photo takes the place of the whole one", async () => {
  await open(compose());
  await attach(whole(), new File(["b"], "b.png", { type: "image/png" }));
  await upload(1).answer();
  await upload(2).answer();
  await click("Edit a.png");
  await type("Alt text", "A sun");
  await click("Done");
  await crop();
  expect(isOff(button)).toBe(true);
  await force();
  expect(asked).toEqual([]);
  // The draft has the whole one, and knows that it must not go out.
  expect(drafted()).toMatchObject({ file: { id: "f1" }, cropping: true });
  expect(await contentOf(upload(3).file)).toBe("part");
  await upload(3).answer();
  expect(drafted()).toMatchObject({
    ...{ file: { id: "f3" }, cropping: false, cropped: true },
    description: "A sun",
  });

  answers.set(`PUT ${api}/files/f3`, json({ id: "f3" }));
  answers.set(post, json({ id: "n1", note: null, warning: "" }, 201));
  await click("Close");
  await click(button);
  const { body } = asked.at(-1) as { body: { post: { fileIds: string[] } } };
  expect(body.post.fileIds).toEqual(["f3", "f2"]);
  // All pictures are let go once: of both files and of the part, and the one
  // that it was cut out of.
  expect(closed).toHaveBeenCalledTimes(4);
});

test("the whole photo comes back, and is what one crops again", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer();
  await crop();
  await upload(2).answer();
  await crop();
  expect(drawn).toEqual(["the whole", "the whole"]);
  await upload(3).answer();
  await click("Undo the crop");
  expect(drafted()).toMatchObject({ file: { id: "f1" }, cropped: false });
  expect(Upload.all).toHaveLength(3);
  expect(has("Undo the crop")).toBe(false);
});

test("a whole photo that its server has deleted is sent again", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer({ keptUntil: "2026-01-01T00:00:00Z" });
  await crop();
  await upload(2).answer();
  await click("Undo the crop");
  expect(await contentOf(upload(3).file)).toBe("the whole");
  expect(drafted()).toMatchObject({ file: { id: "f2" }, cropping: true });
  await upload(3).answer();
  expect(drafted()).toMatchObject({ file: { id: "f3" }, cropped: false });
  expect(has("Undo the crop")).toBe(false);
});

test("nothing is posted after a crop that failed until its author decides", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer();
  await crop();
  await upload(2).answer({}, 409);
  await click("Close");
  expect(text()).toContain("a.png was not cropped. It is full.");
  expect(isOff(button)).toBe(true);
  await force();
  expect(asked).toEqual([]);
  await click("Keep it as it is");
  expect(isOff(button)).toBe(false);
  expect(drafted()).toMatchObject({ file: { id: "f1" }, cropping: false });

  largest = 1;
  await crop();
  await click("Close");
  expect(text()).toContain("a.png was not cropped. The photo is too large");
  expect(isOff(button)).toBe(true);
});

test("a page that is left during a crop does not forget it", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer();
  await crop();
  await open(compose());
  expect(upload(2).aborted).toBe(true);
  expect(text()).toContain("before the cropped photo had arrived");
  expect(isOff(button)).toBe(true);
  await force();
  expect(asked).toEqual([]);
  await click("Edit a.png");
  expect(document.querySelector("dialog")?.textContent).toContain(
    "attach the photo again",
  );
  await click("Close");
  await click("Remove a.png");
  expect(text()).not.toContain("not cropped");
});

test("a photo that is removed takes its crop along", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer();
  await crop();
  await click("Close");
  await click("Remove a.png");
  expect(upload(2).aborted).toBe(true);
  await upload(2).answer();
  expect(document.querySelector(".thumbs")).toBeNull();
  expect(isOff(button)).toBe(true); // It is empty.
  await type("Text", "x");
  expect(isOff(button)).toBe(false);
});

test("a photo counts once while it is cropped", async () => {
  await open(compose({ maxFiles: 2 }));
  await attach(whole());
  await upload(1).answer();
  await crop();
  await click("Close");
  await attach(new File(["b"], "b.png"));
  expect(text()).not.toContain("files at most");
  await attach(new File(["c"], "c.png"));
  expect(text()).toContain("can have 2 files at most");
});

test("Escape leads from the frame back to the photo", async () => {
  await open(compose());
  await attach(whole());
  await upload(1).answer();
  await click("Edit a.png");
  await click("Crop");
  const dialog = document.querySelector("dialog");
  expect(dialog?.textContent).toContain("320 × 160 pixels");
  await act(async () =>
    find("Bottom right corner").dispatchEvent(
      new KeyboardEvent("keydown", { key: "ArrowLeft", bubbles: true }),
    ),
  );
  expect(dialog?.textContent).toContain("316 × 160 pixels");
  await click("Square");
  expect(dialog?.textContent).toContain("170 × 170 pixels");
  await act(async () =>
    dialog?.dispatchEvent(
      new KeyboardEvent("keydown", { key: "Escape", bubbles: true }),
    ),
  );
  expect(document.querySelector("dialog")?.open).toBe(true);
  expect(field("Alt text")).toBeDefined();
  expect(Upload.all).toHaveLength(1);
});

test("what moves or cannot be read is not cropped", async () => {
  await open(compose());
  await attach(
    new File(["a"], "moves.gif", { type: "image/gif" }),
    new File(["b"], "b.pdf", { type: "application/pdf" }),
  );
  await upload(1).answer();
  await upload(2).answer({ type: "application/pdf" });
  for (const name of ["moves.gif", "b.pdf"]) {
    await click(`Edit ${name}`);
    expect(has("Crop"), name).toBe(false);
    await click("Done");
  }
  expect(find("Edit b.pdf").textContent).toBe("b.pdf");
});

const cross = "POST /api/v1/me/crossposts";
const outcome = (account: Account, outcome: string) => ({
  ...{ connection: account.id, account: account.address, outcome },
  ...{ noteId: "n1", warning: "", hints: [], signs: [], scheduled: null },
  problem: outcome === "posted" ? null : { code: "x", message: "No." },
});
const withBob = async () => {
  await act(async () => {
    const details =
      document.querySelector<HTMLDetailsElement>(".crosspost-choice");
    if (details) details.open = true;
    details?.dispatchEvent(new Event("toggle"));
  });
  await act(async () => field(bob.address).click());
};
const filesOf = (n: number) => {
  const { body } = asked.filter(({ what }) => what === cross)[n] ?? {};
  const { targets } = body as { targets: { files: { id: string }[] }[] };
  return targets.map(({ files }) => files.map(({ id }) => id));
};

test("another account that had the whole photo gets the part, too", async () => {
  bob.state = "active"; // In other tests, it needs a new token.
  answers.set("GET /api/v1/me/account-sets", json({ items: [] }));
  answers.set(`${cross}/check`, json({ results: [] }));
  answers.set(
    `GET /api/v1/accounts/${bob.address}/composer`,
    json({ ...compose().data }),
  );
  answers.set(
    cross,
    json({ results: [outcome(alice, "refused"), outcome(bob, "refused")] }),
  );
  await open(compose(), reader("carol"));
  await attach(whole());
  await upload(1).answer();
  await withBob();
  const both = "Post as 2 accounts";
  await act(async () => find(both).click());
  expect(upload(2).url).toContain(bob.address);
  expect(await contentOf(upload(2).file)).toBe("the whole");
  await upload(2).answer();
  expect(filesOf(0)).toEqual([["f1"], ["f2"]]);

  await crop();
  await upload(3).answer();
  await click("Close");
  await act(async () => find(both).click());
  expect(upload(4).url).toContain(bob.address);
  expect(await contentOf(upload(4).file)).toBe("part");
  await upload(4).answer();
  expect(filesOf(1)).toEqual([["f3"], ["f4"]]);

  // The browser has forgotten the part. Its author has only the whole photo.
  const stored = JSON.parse(accountStorage(alice).get("crosspost") ?? "");
  for (const target of stored.targets) target.files = {};
  accountStorage(alice).set("crosspost", JSON.stringify(stored));
  await open(compose(), reader("carol"));
  expect(text()).toContain("a.png, which was cropped here");
  expect(text()).not.toContain("Choose a.png");
  expect(isOff(both)).toBe(true);
});
