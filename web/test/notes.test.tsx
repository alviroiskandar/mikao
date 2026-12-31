// @vitest-environment jsdom
import { act, type ReactElement } from "react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith, refTo, samples } from "../samples/notes";
import { AccountPath } from "../src/notes/account";
import { Note } from "../src/notes/Note";
import type {
  Note as NoteData,
  NoteFile,
  Replies,
  Thread,
} from "../src/pagedata.gen";
import { NoteThread } from "../src/pages/NoteThread";

const all = samples("https://media.example");

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  // Only Date: React's own timers have to run.
  vi.useFakeTimers({ toFake: ["Date"], now: Date.parse("2026-12-01T12:00Z") });
});

const unmount: (() => void)[] = [];
afterEach(async () => {
  await act(async () => {
    for (const end of unmount.splice(0)) end();
  });
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const page = (note: NoteData, open = false) => (
  <AccountPath value="/a/me@misskey.example">
    <Note
      note={note}
      open={open}
      actions={({ id }) => <button type="button">Act on {id}</button>}
    />
  </AccountPath>
);

/** Renders on the server, then hydrates, and expects no difference. */
async function show(element: ReactElement): Promise<Element> {
  const consoleError = vi.spyOn(console, "error");
  const recovered = vi.fn();
  const html = renderToString(element);
  expect(html).not.toContain(" style=");
  document.body.innerHTML = `<div>${html}</div>`;
  const container = document.body.firstElementChild as Element;
  await act(async () => {
    const root = hydrateRoot(container, element, {
      onRecoverableError: recovered,
    });
    unmount.push(() => root.unmount());
  });
  expect(consoleError).not.toHaveBeenCalled();
  expect(recovered).not.toHaveBeenCalled();
  return container;
}

const showNote = (changes: Partial<NoteData>) => show(page(noteWith(changes)));

async function click(container: Element, name: string) {
  const button = [...container.querySelectorAll("button")].find((candidate) =>
    candidate.textContent?.startsWith(name),
  );
  if (button === undefined) throw new Error(`no button "${name}"`);
  await act(async () => button.click());
}

const file = (changes: Partial<NoteFile>): NoteFile => ({
  id: "f1",
  name: "a.png",
  type: "image/png",
  size: 1,
  url: "https://media.example/a.png",
  thumbnailUrl: "",
  description: "",
  sensitive: false,
  width: 30,
  height: 20,
  ...changes,
});

test.each(all)(
  "$title is the same on the server and in the browser",
  async ({ note }) => {
    await show(page(note));
    await show(page(note, true));
  },
);

test.each(all)("$title has no unsafe link or element", async ({ note }) => {
  const container = await show(page(note, true));
  for (const button of container.querySelectorAll("button")) {
    if (/^(Show|Sensitive)/.test(button.textContent ?? "")) {
      await act(async () => button.click());
    }
  }
  expect(container.querySelector("script, iframe, style, form")).toBeNull();
  for (const link of container.querySelectorAll("a")) {
    const href = link.getAttribute("href") ?? "";
    if (href.startsWith("/a/me@misskey.example/")) continue;
    expect(href).toMatch(/^https?:\/\//);
    expect(link.rel).toContain("noopener");
    expect(link.rel).toContain("noreferrer");
    expect(link.getAttribute("referrerpolicy")).toBe("no-referrer");
  }
  for (const image of container.querySelectorAll("img")) {
    expect(image.getAttribute("src")).toMatch(/^https:\/\/media\.example\//);
    expect(image.getAttribute("referrerpolicy")).toBe("no-referrer");
    expect(image.hasAttribute("alt")).toBe(true);
  }
});

test("times are absolute on the server and relative in the browser", async () => {
  const note = noteWith({ createdAt: "2026-12-01T09:30:00.000Z" });
  expect(renderToString(page(note))).toContain(">2026-12-01 09:30 UTC</time>");
  const container = await show(page(note));
  expect(container.querySelector("time")?.textContent).toBe("2 h ago");
});

test("a content warning hides everything until asked", async () => {
  const container = await showNote({
    cw: "Spoiler",
    text: "The butler",
    files: [file({})],
    renote: refTo(noteWith({ id: "n2", text: "Quoted" })),
  });
  expect(container.textContent).toContain("Spoiler");
  expect(container.innerHTML).not.toMatch(/butler|a\.png|Quoted/);
  await click(container, "Show content (10 characters, 1 file, quote)");
  expect(container.innerHTML).toMatch(/butler.*a\.png.*Quoted/);
  await click(container, "Hide content");
  expect(container.innerHTML).not.toContain("butler");
});

test("an empty content warning hides the content too", async () => {
  const container = await showNote({ cw: "", text: "secret" });
  expect(container.textContent).not.toContain("secret");
});

test("a hidden note says so and shows nothing else", async () => {
  // Misskey sends no text with it; should one slip in, it stays hidden.
  const container = await showNote({ hidden: true, text: "secret", cw: "cw" });
  expect(container.textContent).toContain("does not let this account see");
  expect(container.textContent).not.toMatch(/secret|cw/);
});

test("a missing original is either deleted or a link", async () => {
  let container = await showNote({
    text: "a",
    reply: { id: "n9", deleted: true, note: null },
  });
  expect(container.textContent).toContain(
    "The note this replies to was deleted",
  );
  container = await showNote({
    renote: { id: "n9", deleted: false, note: null },
  });
  const link = [...container.querySelectorAll("a")].at(-1);
  expect(link?.textContent).toBe("Show the renoted note");
  expect(link?.getAttribute("href")).toBe("/a/me@misskey.example/notes/n9");
});

test("the picture of the author leads to their profile, as the name does", async () => {
  const container = await showNote({ text: "a" });
  const [picture] = container.querySelectorAll(".note-header .avatar-link");
  const name = container.querySelector(".note-header .name");
  expect(picture?.querySelector(".avatar")).not.toBeNull();
  expect(picture?.getAttribute("href")).toMatch(/\/users\//);
  expect(picture?.getAttribute("href")).toBe(name?.getAttribute("href"));
  // Keyboards and screen readers have the name for that.
  expect(picture?.getAttribute("tabindex")).toBe("-1");
  expect(picture?.getAttribute("aria-hidden")).toBe("true");
});

test("actions are for the original of a renote, once", async () => {
  const original = noteWith({ id: "n2", text: "b" });
  let container = await showNote({ renote: refTo(original) });
  expect(container.textContent?.match(/Act on \w+/g)).toEqual(["Act on n2"]);
  container = await showNote({ text: "a quote", renote: refTo(original) });
  expect(container.textContent?.match(/Act on \w+/g)).toEqual(["Act on n1"]);
});

test("notes in notes end at the second level", async () => {
  const cyclic = noteWith({ text: "again" });
  cyclic.renote = refTo(cyclic);
  cyclic.reply = refTo(cyclic);
  const container = await show(page(cyclic));
  expect(container.querySelectorAll("article")).toHaveLength(3);

  const pure = noteWith({});
  pure.renote = refTo(pure);
  expect((await show(page(pure))).textContent).toContain("Show the renoted");
});

test("sensitive media loads only after a click", async () => {
  const container = await showNote({ files: [file({ sensitive: true })] });
  expect(container.innerHTML).not.toContain("media.example");
  await click(container, "Sensitive image");
  expect(container.querySelector("img")?.width).toBe(30);
  await click(container, "Hide");
  expect(container.innerHTML).not.toContain("media.example");
});

test("large photos and videos keep their shape in a wide note", async () => {
  const container = await showNote({
    files: [
      file({ id: "1", width: 2400, height: 1600 }),
      file({ id: "2", type: "video/mp4", width: 1080, height: 1920 }),
      file({ id: "3", width: 1, height: 9000 }),
    ],
  });
  const sizes = [...container.querySelectorAll(".media :is(img, video)")].map(
    (one) => [one.getAttribute("width"), one.getAttribute("height")],
  );
  expect(sizes).toEqual([
    ["720", "480"],
    ["1", "480"],
    ["270", "480"],
  ]);
});

test("files show by their type", async () => {
  const container = await showNote({
    files: [
      file({
        id: "1",
        description: "A tree",
        thumbnailUrl: "https://t.example/",
      }),
      file({ id: "2", type: "video/mp4" }),
      file({ id: "3", type: "audio/ogg" }),
      file({ id: "4", type: "image/tiff", name: "x\u202egnp.exe" }),
      file({ id: "5", type: "text/html", url: "data:text/html,x" }),
    ],
  });
  const image = container.querySelector("img");
  expect(image?.alt).toBe("A tree");
  expect(image?.src).toBe("https://t.example/");
  expect([image?.width, image?.height]).toEqual([30, 20]);
  expect(container.querySelector("video")?.preload).toBe("none");
  expect(container.querySelector("audio")?.preload).toBe("none");
  expect(container.textContent).toContain("xgnp.exe");
  expect(container.innerHTML).not.toContain("data:");
});

test("the original shows if the preview of an image is broken", async () => {
  const container = await showNote({
    files: [file({ type: "image/avif", thumbnailUrl: "https://t.example/" })],
  });
  const image = container.querySelector("img") as HTMLImageElement;
  const fail = () => act(async () => image.dispatchEvent(new Event("error")));
  expect(image.src).toBe("https://t.example/");
  await fail();
  expect(image.src).toBe("https://media.example/a.png");
  // If that fails too, it stays, with its description.
  await fail();
  expect(image.src).toBe("https://media.example/a.png");
});

test("what browsers cannot show has only its preview", async () => {
  const container = await showNote({
    files: [file({ type: "image/heic", thumbnailUrl: "https://t.example/" })],
  });
  const image = container.querySelector("img") as HTMLImageElement;
  await act(async () => image.dispatchEvent(new Event("error")));
  expect(image.src).toBe("https://t.example/");
});

test("animated images play, but for large ones and without motion", async () => {
  const gif = { type: "image/gif", thumbnailUrl: "https://t.example/" };
  let container = await showNote({ files: [file(gif)] });
  expect(container.querySelector("img")?.src).toBe(
    "https://media.example/a.png",
  );
  const still = container.querySelector("source");
  expect(still?.media).toBe("(prefers-reduced-motion: reduce)");
  expect(still?.srcset).toBe("https://t.example/");
  container = await showNote({ files: [file({ ...gif, size: 20_000_000 })] });
  expect(container.querySelector("img")?.src).toBe("https://t.example/");
});

test("reactions show their emoji or name, and one's own", async () => {
  const container = await showNote({
    reactions: [
      { reaction: "👍", url: "", count: 3, mine: false, usable: true },
      {
        reaction: ":cat@.:",
        url: "https://media.example/cat.png",
        count: 2,
        mine: true,
        usable: true,
      },
      {
        reaction: ":dog@a.example:",
        url: "",
        count: 1,
        mine: false,
        usable: true,
      },
    ],
  });
  const items = [...container.querySelectorAll(".reactions li")];
  expect(items.map((item) => item.textContent)).toEqual([
    "👍 3",
    " 2 (one is yours)",
    ":dog: 1",
  ]);
  expect(items[1]?.querySelector("img")?.alt).toBe(":cat:");

  const image = container.querySelector(".reactions img");
  await act(async () => image?.dispatchEvent(new Event("error")));
  expect(items[1]?.textContent).toBe(":cat: 2 (one is yours)");
});

test("many reactions are cut, but never one's own", async () => {
  const reactions = Array.from({ length: 500 }, (_, i) => ({
    reaction: `:e${i}@.:`,
    url: "",
    count: 1,
    mine: i === 400,
    usable: true,
  }));
  const container = await showNote({ reactions });
  expect(container.querySelectorAll(".reactions li")).toHaveLength(32);
  expect(container.textContent).toContain(":e400:");
  await click(container, "469 more");
  expect(container.querySelectorAll(".reactions li")).toHaveLength(500);
});

test("a poll shows votes, shares and its end", async () => {
  const poll = {
    multiple: false,
    expiresAt: "2026-12-01T13:30:00.000Z",
    choices: [
      { text: "Yes", votes: 1, mine: true },
      { text: "No", votes: 2, mine: false },
    ],
  };
  let container = await showNote({ hasPoll: true, poll });
  expect(container.textContent).toContain("Yes (your vote) 1 vote, 33%");
  expect(container.textContent).toContain("No 2 votes, 67%");
  expect(container.textContent).toContain("3 votes - end: in 1 h");
  container = await showNote({
    hasPoll: true,
    poll: { ...poll, expiresAt: "2026-12-01T11:00:00.000Z" },
  });
  expect(container.textContent).toContain("ended 1 h ago");
  container = await showNote({ hasPoll: true });
  expect(container.textContent).toContain("It has a poll.");
});

test("a long text opens on request", async () => {
  const text = `${"word ".repeat(1000)}end`;
  const container = await showNote({ text });
  expect(container.textContent).not.toContain("end");
  await click(container, "Show more");
  expect(container.textContent).toContain("word end");
  await click(container, "Show less");
  expect(container.textContent).not.toContain("end");
});

test("a text is never cut inside a character", async () => {
  const container = await showNote({ text: `a${"😀".repeat(1000)}` });
  expect(container.querySelector(".mfm")?.textContent?.isWellFormed()).toBe(
    true,
  );
});

/** As many notes as a thread can have; internal/service/thread.go. */
function longest(notes: NoteData[]): Thread {
  let used = 0;
  const next = () => {
    const note = notes[used++ % notes.length] ?? noteWith({});
    return { ...note, id: `t${used}`, repliesCount: 9 };
  };
  const replies = (length: number, nested: number): Replies => ({
    items: Array.from({ length }, (_, i) => ({
      note: next(),
      replies: i < nested ? replies(3, 0) : null,
    })),
    next: "x",
  });
  return {
    note: next(),
    ancestors: Array.from({ length: 10 }, next),
    replies: replies(20, 5),
  };
}

test("a page full of hostile notes stays within the renderer's limits", () => {
  const texts = [
    ">".repeat(8192),
    ">\t".repeat(4096),
    ">\u3000".repeat(4096),
    "> ".repeat(4096),
    "[".repeat(8192),
    "@a ".repeat(2700),
    ":a: ".repeat(2700),
    `${"$[x4 $[spin ".repeat(700)}`,
    `${"$[scale.x=5 **<i>".repeat(5)}x${"</i>**]".repeat(5)}`.repeat(100),
  ];
  const url = `https://media.example/${"a".repeat(378)}`;
  const emojis = { a: url };
  const hostileNote = (i: number, text: string) => {
    const name = ":a: ".repeat(100);
    const inner = noteWith({
      id: `r${i}`,
      text,
      emojis,
      author: { ...noteWith({}).author, name, emojis },
      files: Array.from({ length: 99 }, (_, id) =>
        file({ id: `${id}`, sensitive: true }),
      ),
      hasPoll: true,
      poll: {
        multiple: false,
        expiresAt: null,
        choices: Array(99).fill({ text: name, votes: 1, mine: false }),
      },
    });
    return {
      ...inner,
      id: `n${i}`,
      reply: refTo(inner),
      renote: refTo(inner),
      reactions: Array.from({ length: 99 }, (_, id) => ({
        reaction: `:a${id}@.:`,
        url,
        count: 1,
        mine: false,
        usable: true,
      })),
    };
  };
  const hostile = Array.from({ length: 30 }, (_, i) => {
    const text = texts[i % texts.length] ?? "";
    return hostileNote(i, text);
  });
  const emojiOnly = hostile.map((_, i) => hostileNote(i, ":a: ".repeat(2000)));
  const list = (notes: NoteData[]) =>
    notes.map((note) => <Note key={note.id} note={note} />);

  // Go waits 500 ms. React's development build, used here, takes about
  // twice as long as the renderer's. Measured is what this process
  // computed, as the host may be busy.
  const pages = [hostile, emojiOnly].flatMap((notes) => [
    list(notes),
    <NoteThread key="thread" data={{ thread: longest(notes), first: true }} />,
  ]);
  for (const page of pages) {
    let best = Number.POSITIVE_INFINITY;
    for (let run = 0; run < 5 && best > 800; run++) {
      const start = process.cpuUsage();
      const html = renderToString(page);
      best = Math.min(best, process.cpuUsage(start).user / 1000);
      // Go accepts 8 MiB.
      expect(Buffer.byteLength(html)).toBeLessThan(8 << 20);
      expect(html).toContain(url);
    }
    expect(best).toBeLessThan(800);
  }
}, 60_000);
