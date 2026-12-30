// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test } from "vitest";

import { noteWith } from "../samples/notes";
import type { Account, Note, Page, Poll } from "../src/pagedata.gen";
import { reader, withPosts } from "./pages";
import {
  alice,
  answers,
  api,
  asked,
  click,
  find,
  has,
  json,
  open as openAs,
  setUp,
  tearDown,
  text,
} from "./writing";

// What one can do with the posts of a Mastodon server.

const account: Account = { ...alice, can: withPosts };
const heart = (count: number, mine = false) => [
  { reaction: "\u2764", url: "", count, mine, usable: true },
];
const theirs = (changes: Partial<Note> = {}) =>
  noteWith({
    id: "1",
    text: "x",
    content: [{ kind: "paragraph", in: [{ kind: "text", text: "x" }] }],
    author: { ...noteWith({}).author, id: "7", username: "bob" },
    accepts: "likes",
    quotable: "yes",
    ...changes,
  });
const thread = (note: Note): Page => ({
  name: "note",
  data: {
    thread: { note, ancestors: [], replies: { items: [], next: null } },
    first: true,
  },
});
const open = (changes: Partial<Note> = {}, as = account) =>
  openAs(thread(theirs(changes)), reader("carol"), as);
const dialog = () => document.querySelector("dialog") as Element;
const changed = (changes: Partial<Note>) =>
  json({ account: "", note: theirs(changes) });

beforeEach(setUp);
afterEach(tearDown);

test("a post is favorited and boosted, in these words", async () => {
  await open({ renotesCount: 2, visibility: "home" });
  expect(has("React")).toBe(false);
  answers.set(
    `PUT ${api}/notes/1/reaction`,
    changed({ reactions: heart(1, true) }),
  );
  await click("Favorite");
  expect(asked[0]?.body).toEqual({ reaction: "\u2764" });
  answers.set(`DELETE ${api}/notes/1/reaction`, changed({}));
  await click("Remove Favorite");
  expect(has("Favorite")).toBe(true);

  await click("Boost");
  expect(dialog().textContent).toContain("Boost as alice@misskey.example?");
  answers.set(
    `POST ${api}/notes/1/renotes`,
    json({ account: "", id: "9", note: null, warning: "" }, 201),
  );
  await act(async () => find("Boost", dialog()).click());
  expect(text()).toContain("Boosted as alice@misskey.example.");
  expect(text()).not.toMatch(/renote|\bnote\b/i);
});

test("a click on the hearts of others favorites a post, too", async () => {
  await open({ reactions: heart(2) });
  const hearts = () =>
    document.querySelector(".reactions button") as HTMLButtonElement;
  expect(hearts().getAttribute("aria-description")).toBe("Favorite");
  answers.set(
    `PUT ${api}/notes/1/reaction`,
    changed({ reactions: heart(3, true) }),
  );
  await act(async () => hearts().click());
  expect(asked[0]?.body).toEqual({ reaction: "\u2764" });
  expect(hearts().getAttribute("aria-description")).toBe(
    "Remove your favorite",
  );
});

test("a boost of before is taken back by the id of the post", async () => {
  await open({ renotesCount: 1, renoted: true });
  expect(has("Boost")).toBe(false);
  answers.set(`DELETE ${api}/notes/1/renotes`, changed({ renotesCount: 0 }));
  await click("Take back the boost");
  expect(text()).toContain("The boost is taken back.");
  expect(has("Boost")).toBe(true);
});

test("the author decides about quotes", async () => {
  await open();
  expect(has("Quote")).toBe(true);
  await open({ quotable: "no" });
  expect(has("Quote")).toBe(false);
  expect(has("Boost")).toBe(true);
});

const poll = (changes: Partial<Poll> = {}): Poll => ({
  multiple: true,
  expiresAt: "2099-01-01T00:00:00Z",
  choices: ["a", "b", "c"].map((text) => ({ text, votes: 0, mine: false })),
  ...changes,
});

test("one votes for several choices at once", async () => {
  await open({ hasPoll: true, poll: poll() });
  expect(has("Vote")).toBe(false);
  const choose = (name: string) =>
    act(async () =>
      document
        .querySelector<HTMLInputElement>(`[aria-label="Choose ${name}"]`)
        ?.click(),
    );
  await choose("c");
  await choose("b");
  await choose("a");
  await choose("b");
  await click("Vote");
  expect(
    [...dialog().querySelectorAll("li")].map(({ textContent }) => textContent),
  ).toEqual(["a", "c"]);
  // The answer does not have the post.
  answers.set(`POST ${api}/notes/1/votes`, json({ account: "", note: null }));
  await act(async () => find("Vote", dialog()).click());
  expect(asked[0]?.body).toEqual({ choices: [0, 2] });
  expect(text().match(/your vote/g)).toHaveLength(2);
  expect(document.querySelector("[aria-label^=Choose]")).toBeNull();
});

test("nobody votes in a poll that is closed to them", async () => {
  await open({ hasPoll: true, poll: poll({ closed: true }) });
  expect(document.querySelector("[aria-label^=Choose]")).toBeNull();
  await open({ hasPoll: true, poll: poll({ closed: true, multiple: false }) });
  expect(has("Vote for a")).toBe(false);
  await open({ hasPoll: true, poll: poll({ multiple: false }) });
  expect(has("Vote for a")).toBe(true);
});

test("a connection of before offers nothing that it lacks", async () => {
  await open({}, { ...account, lacks: ["write:notes", "write:reactions"] });
  for (const name of ["Reply", "Boost", "Quote", "Favorite", "Delete"]) {
    expect(has(name)).toBe(false);
  }
});
