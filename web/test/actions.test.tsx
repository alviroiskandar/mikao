// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith, refTo } from "../samples/notes";
import type { Note, Page } from "../src/pagedata.gen";
import { limits } from "./pages";
import {
  answers,
  api,
  asked,
  click,
  find,
  has,
  json,
  open,
  refusal,
  setUp,
  tearDown,
  text,
  type,
} from "./writing";

const bob = { ...noteWith({}).author, id: "u2", username: "bob" };
const by = (author: Note["author"], changes: Partial<Note> = {}) =>
  noteWith({ id: "n1", text: "hello", author, ...changes });
const theirs = (changes?: Partial<Note>) => by(bob, changes);
const own = (changes?: Partial<Note>) => by(noteWith({}).author, changes);
const thread = (note: Note): Page => ({
  name: "note",
  data: {
    thread: { note, ancestors: [], replies: { items: [], next: null } },
    first: true,
  },
});

const offered = () =>
  ["Reply", "Renote", "Quote", "React", "Like", "Delete"].filter(has);

beforeEach(() => {
  setUp();
  answers.set(
    `GET ${api}/emojis`,
    json({
      items: [
        { name: "cat", url: "https://m.example/cat.png", category: "Animals" },
        { name: "rude", url: "https://m.example/r.png", sensitive: true },
        { name: "here", url: "https://m.example/h.png", localOnly: true },
      ],
    }),
  );
});
afterEach(tearDown);

test.each([
  ["public", theirs(), "Reply Renote Quote React"],
  ["one's own", own(), "Reply Renote Quote React Delete"],
  ["home", theirs({ visibility: "home" }), "Reply Renote Quote React"],
  ["followers", theirs({ visibility: "followers" }), "Reply React"],
  [
    "one's own for followers",
    own({ visibility: "followers" }),
    "Reply Renote Quote React Delete",
  ],
  ["direct", theirs({ visibility: "specified" }), "Reply React"],
  ["one's own, direct", own({ visibility: "specified" }), "Reply React Delete"],
  ["likes only", theirs({ accepts: "likes" }), "Reply Renote Quote Like"],
  ["hidden", theirs({ hidden: true }), ""],
  [
    "of the same name elsewhere",
    theirs({ author: { ...noteWith({}).author, host: "b.example" } }),
    "Reply Renote Quote React",
  ],
])("what is offered: %s", async (_, note, want) => {
  await open(thread(note));
  expect(offered().join(" ")).toBe(want);
});

const reactions = () =>
  [...document.querySelectorAll(".reactions li")].map(
    (item) =>
      `${item.textContent}${item.querySelector("[aria-pressed=true]") ? ", yours" : ""}`,
  );

test("a reaction shows at once and is undone if it fails", async () => {
  await open(
    thread(
      theirs({
        reactions: [
          { reaction: "👍", url: "", count: 2, mine: false, usable: true },
        ],
      }),
    ),
  );
  let answer: (response: Response) => void = () => {};
  const path = `PUT ${api}/notes/n1/reaction`;
  answers.set(path, () => new Promise((done) => (answer = done)));
  await click("React");
  await type("Search", "cat");
  await click(":cat:");
  expect(asked.at(-1)).toEqual({ what: path, body: { reaction: ":cat:" } });
  expect(reactions()).toEqual(["👍 2", " 1, yours"]);
  await act(async () => answer(refusal("blocked", 403)() as Response));
  expect(reactions()).toEqual(["👍 2"]);
  expect(text()).toContain("Because of blocked.");

  // The server took another one.
  answers.set(
    path,
    json({
      account: "",
      note: theirs({
        reactions: [
          { reaction: "\u2764", url: "", count: 1, mine: true, usable: true },
        ],
      }),
    }),
  );
  await click("React");
  await type("Search", "thumbs");
  await click("👍 thumbs up yes good like");
  expect(reactions()).toEqual(["\u2764 1, yours"]);
  expect(text()).toContain("took a heart instead");

  // Nor is it another one if it only looks different.
  await click("React");
  await type("Search", "red heart");
  await click("❤️ red heart love");
  expect(text()).not.toContain("took a heart instead");

  answers.set(`DELETE ${api}/notes/n1/reaction`, refusal("rate_limited", 429));
  await click("Remove Reaction");
  expect(reactions()).toHaveLength(1);
  expect(text()).toContain("Because of rate_limited.");
  answers.set(
    `DELETE ${api}/notes/n1/reaction`,
    json({ account: "", note: null }),
  );
  await click("Remove Reaction");
  expect(reactions()).toEqual([]);
});

test("the picker offers what the note accepts, and only renders what shows", async () => {
  await open(thread(theirs({ accepts: "nonSensitive" })));
  await click("React");
  const list = document.querySelector(".emoji-list") as HTMLElement;
  expect(list.querySelectorAll("button").length).toBeLessThan(150);
  await type("Search", "RUDE");
  expect(text()).toContain("There is no such emoji.");
  await type("Search", ":her");
  expect(has(":here:")).toBe(true);

  await open(thread(theirs({ author: { ...bob, host: "b.example" } })));
  await click("React");
  await type("Search", "here");
  expect(has(":here:")).toBe(false);
  await type("Search", "rude");
  expect(has(":rude:")).toBe(true);
});

test("the picker lies over the page until it is closed or used", async () => {
  await open(thread(theirs()));
  await click("React");
  const picker = document.querySelector("dialog") as HTMLDialogElement;
  expect(picker.open).toBe(true);
  expect(picker.querySelector("h2")?.textContent).toBe("Add a reaction");
  await click("Close");
  expect(document.querySelector("dialog")).toBeNull();
  expect(find("React").getAttribute("aria-expanded")).toBe("false");
});

test("closing a reply keeps the draft and says so", async () => {
  answers.set(
    `GET ${api}/composer?reply=n1`,
    json({
      ...limits,
      target: {
        note: theirs(),
        quote: false,
        visibilities: ["public"],
        localOnly: false,
        recipients: [],
        omitted: 0,
      },
    }),
  );
  await open(thread(theirs()));
  await click("Reply");
  const reply = () => document.querySelector("dialog");
  // One sees what one answers.
  expect(reply()?.querySelector(".answered")?.textContent).toContain("hello");
  await click("Close");
  expect(text()).not.toContain("draft");
  await click("Reply");
  await type("Text", "Not yet");
  await click("Close");
  expect(reply()).toBeNull();
  expect(text()).toContain("Your reply is kept as a draft.");

  // Without room for more, it asks, although an older draft is there.
  await click("Reply");
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("full");
  });
  await type("Text", "Lost?");
  vi.mocked(confirm).mockReturnValueOnce(false);
  await click("Close");
  expect(reply()).not.toBeNull();
  await click("Close");
  expect(reply()).toBeNull();
  expect(confirm).toHaveBeenCalledTimes(2);
  expect(text()).not.toContain("kept as a draft");
  vi.restoreAllMocks();
});

test("a renote names the account, and is sent once", async () => {
  await open(thread(theirs({ renotesCount: 1 })));
  await click("Renote");
  expect(document.querySelector("dialog h2")?.textContent).toBe(
    "Renote as alice@misskey.example?",
  );
  const confirmIt = () =>
    act(async () =>
      find("Renote", document.querySelector("dialog") as Element).click(),
    );
  const path = `POST ${api}/notes/n1/renotes`;
  answers.set(path, () => Promise.reject(new TypeError("lost")));
  await confirmIt();
  expect(document.querySelector("dialog")?.textContent).toContain(
    "may have been renoted or not. You can safely try again here.",
  );
  answers.set(
    path,
    json(
      {
        account: "alice@misskey.example",
        id: "r1",
        note: null,
        warning: "It is public now.",
      },
      201,
    ),
  );
  await confirmIt();
  const [first, second] = asked.map(({ body }) => body);
  expect(first).toEqual({ key: expect.any(String) });
  expect(second).toEqual(first);
  expect(text()).toContain("It is public now.");
  expect(text()).toContain("2 renotes");
  expect(has("Renote")).toBe(false);

  answers.set(
    `DELETE ${api}/renotes/r1`,
    () => new Response(null, { status: 204 }),
  );
  await click("Take back the renote");
  expect(text()).toContain("1 renote");
  expect(has("Renote")).toBe(true);
});

test("one's own renote can be taken back where it shows", async () => {
  const renote = own({ id: "r1", text: "", renote: refTo(theirs()) });
  await open(thread(renote));
  answers.set(
    `DELETE ${api}/renotes/r1`,
    () => new Response(null, { status: 204 }),
  );
  await click("Take back the renote");
  expect(text()).toContain("It was deleted.");

  // Also if the original is gone.
  const gone = { id: "n1", deleted: true, note: null };
  await open(thread({ ...renote, renote: gone }));
  expect(has("Take back the renote")).toBe(true);
  expect(has("Reply")).toBe(false);
  await open(thread(theirs({ id: "r2", text: "", renote: gone })));
  expect(has("Take back the renote")).toBe(false);
});

test("a deletion is confirmed", async () => {
  await open(thread(own()));
  await click("Delete");
  expect(asked).toEqual([]);
  const dialog = document.querySelector("dialog") as Element;
  expect(dialog.textContent).toContain(
    "replies to it and quotes of it by others",
  );
  answers.set(`DELETE ${api}/notes/n1`, refusal("rate_limited", 429));
  await act(async () => find("Delete", dialog).click());
  expect(dialog.textContent).toContain("Because of rate_limited.");
  answers.set(
    `DELETE ${api}/notes/n1`,
    () => new Response(null, { status: 204 }),
  );
  await act(async () => find("Delete", dialog).click());
  expect(text()).toContain("It was deleted.");
});

test("votes", async () => {
  const choices = (mine: boolean) => [
    { text: "yes", votes: 1, mine },
    { text: "no", votes: 0, mine: false },
  ];
  const poll = { multiple: false, expiresAt: null, choices: choices(false) };
  await open(thread(theirs({ poll, hasPoll: true })));
  await click("Vote for yes");
  const dialog = document.querySelector("dialog") as Element;
  expect(dialog.textContent).toContain("Vote as alice@misskey.example?");
  answers.set(
    `POST ${api}/notes/n1/votes`,
    json({
      account: "",
      note: theirs({
        poll: { ...poll, choices: choices(true) },
        hasPoll: true,
      }),
    }),
  );
  await act(async () => find("Vote", dialog).click());
  expect(asked[0]?.body).toEqual({ choice: 0 });
  expect(text()).toContain("(your vote)");
  expect(has("Vote for no")).toBe(false);

  const ended = { ...poll, expiresAt: "2020-01-01T00:00:00Z" };
  await open(thread(theirs({ poll: ended, hasPoll: true })));
  expect(has("Vote for yes")).toBe(false);
});

test("a reply is written in place", async () => {
  await open(thread(theirs()));
  expect(find("Reply").getAttribute("href")).toBe(
    "/a/alice@misskey.example/compose?reply=n1",
  );
  answers.set(
    `GET ${api}/composer?reply=n1`,
    json({
      textLimit: 100,
      fileLimit: 100,
      ...limits,
      target: {
        note: theirs(),
        quote: false,
        visibilities: ["public"],
        localOnly: false,
        recipients: [bob],
        omitted: 0,
      },
    }),
  );
  await click("Reply");
  expect(text()).toContain("Goes to @bob.");
  await type("Text", "hi");
  await click("Close");
  await click("Reply"); // The draft is still there.
  answers.set(
    `POST ${api}/notes`,
    json(
      {
        account: "alice@misskey.example",
        id: "p1",
        note: null,
        warning: "It is home now.",
      },
      201,
    ),
  );
  await click("Post as alice@misskey.example");
  expect(asked.at(-1)?.body).toMatchObject({ post: { text: "hi" } });
  expect(text()).toContain("Posted as alice@misskey.example.");
  expect(text()).toContain("It is home now.");
  expect(text()).toContain("1 reply");
  expect(document.querySelector("form")).toBeNull();
});

test("a problem with the note is told in place of the composer", async () => {
  await open(thread(theirs()));
  answers.set(`GET ${api}/composer?quote=n1`, refusal("not_to_pass_on", 403));
  await click("Quote");
  expect(text()).toContain("Because of not_to_pass_on.");
  await click("Close");
  expect(text()).not.toContain("Because of");
  vi.restoreAllMocks();
});
