// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test } from "vitest";

import { noteWith, refTo } from "../samples/notes";
import { nameOn, writerOf } from "../src/notes/original";
import type { Account, DeletionOutcome, Note, Page } from "../src/pagedata.gen";
import { accounts } from "./pages";
import {
  alice,
  answers,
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
} from "./writing";

const bob = accounts[1] as Account;
const author = noteWith({}).author;
const own = noteWith({ id: "n1", text: "hello" });
/** What bob has written, as the server of alice has it. */
const copy = noteWith({
  id: "n2",
  text: "a copy",
  author: { ...author, id: "u9", username: "Bob", host: "short.example" },
  uri: "http://localhost:3000/users/bob/statuses/77",
});
const thread = (note: Note, ...replies: Note[]): Page => ({
  name: "note",
  data: {
    thread: {
      note,
      ancestors: [],
      replies: {
        items: replies.map((note) => ({ note, replies: null })),
        next: null,
      },
    },
    first: true,
  },
});

const copies = (page: Account, id: string) =>
  `GET /api/v1/me/crossposts/copies?connection=${page.id}&note=${id}`;
const deletions = "POST /api/v1/me/crossposts/deletions";
const found = (account: Account, id: string, note: Note | null) =>
  json({
    items: [
      {
        connection: account.id,
        account: account.address,
        id,
        note,
        problem: null,
      },
    ],
  });
const result = (account: Account, id: string, outcome: DeletionOutcome) =>
  json({
    results: [
      {
        connection: account.id,
        account: account.address,
        id,
        outcome,
        problem:
          outcome === "deleted" || outcome === "gone"
            ? null
            : { code: "rate_limited", message: "Because of a limit." },
      },
    ],
  });
const dialog = () => document.querySelector("dialog");
const confirm = () =>
  act(async () => find("Delete", dialog() as Element).click());

beforeEach(() => {
  setUp();
  bob.state = "active";
});
afterEach(tearDown);

test("a deletion is confirmed, and can be tried again", async () => {
  await open(thread(own));
  answers.set(copies(alice, "n1"), found(alice, "n1", own));
  await click("Delete");
  expect(dialog()?.textContent).toContain(
    `Delete this note of ${alice.address}?`,
  );
  expect(dialog()?.textContent).toContain("hello");
  expect(dialog()?.textContent).toContain(
    "replies to it and quotes of it by others",
  );
  expect(asked.map(({ what }) => what)).toEqual([copies(alice, "n1")]);
  answers.set(deletions, result(alice, "n1", "stays"));
  await confirm();
  expect(dialog()?.textContent).toContain("Because of a limit.");
  expect(text()).not.toContain("It was deleted.");
  answers.set(deletions, result(alice, "n1", "unknown"));
  await confirm();
  expect(dialog()?.textContent).toContain("You can safely try again.");
  answers.set(deletions, result(alice, "n1", "gone"));
  await confirm();
  expect(dialog()).toBeNull();
  expect(text()).toContain("It was deleted.");
});

test("a copy is deleted where it comes from, and by the account that wrote it", async () => {
  await open(thread(own, copy, noteWith({ id: "n3", renote: refTo(copy) })));
  // Its server may lie: the question shows what is really deleted.
  answers.set(
    copies(alice, "n2"),
    found(bob, "77", noteWith({ id: "77", text: "the original" })),
  );
  const [, button] = [
    ...document.querySelectorAll<HTMLButtonElement>("button.bad-button"),
  ];
  await act(async () => button?.click());
  expect(dialog()?.textContent).toContain(
    `Delete this note of ${bob.address}?`,
  );
  expect(dialog()?.textContent).toContain("the original");
  expect(dialog()?.textContent).not.toContain("a copy");
  answers.set(deletions, result(bob, "77", "deleted"));
  await confirm();
  expect(asked.at(-1)?.body).toEqual({
    notes: [{ connection: bob.id, id: "77" }],
  });
  expect(text()).not.toContain("a copy");
  expect(text()).toContain("hello");
});

/** Answers with the note of alice and what bob has posted with it. */
const together = (problem: string | null = null) =>
  json({
    items: [
      {
        connection: alice.id,
        account: alice.address,
        id: "n1",
        note: own,
        problem: null,
      },
      {
        connection: bob.id,
        account: bob.address,
        id: "77",
        note: problem ? null : noteWith({ id: "77", text: "in other words" }),
        problem: problem && { code: "unreachable", message: problem },
      },
    ],
  });
/** Answers with what became of one note of each account. */
const both = (first: DeletionOutcome, second: DeletionOutcome) =>
  json({
    results: (
      [
        [alice, "n1", first],
        [bob, "77", second],
      ] as const
    ).map(([account, id, outcome]) => ({
      connection: account.id,
      account: account.address,
      id,
      outcome,
      problem: ["deleted", "gone"].includes(outcome)
        ? null
        : { code: "rate_limited", message: "Because of a limit." },
    })),
  });
const boxes = () => [
  ...document.querySelectorAll<HTMLInputElement>("dialog input"),
];
const press = (name: string) =>
  act(async () => find(name, dialog() as Element).click());

test("what was posted together is deleted together, and what fails again", async () => {
  await open(thread(own, copy));
  answers.set(copies(alice, "n1"), together());
  await act(async () =>
    document.querySelector<HTMLButtonElement>("button.bad-button")?.click(),
  );
  expect(dialog()?.textContent).toContain(bob.address);
  expect(dialog()?.textContent).toContain("in other words");
  expect(boxes().map((box) => [box.checked, box.disabled])).toEqual([
    [true, true],
    [true, false],
  ]);
  answers.set(deletions, both("deleted", "stays"));
  await press("Delete 2 notes");
  expect(asked.at(-1)?.body).toEqual({
    notes: [
      { connection: alice.id, id: "n1" },
      { connection: bob.id, id: "77" },
    ],
  });
  expect(dialog()?.textContent).toContain("Because of a limit.");
  expect(boxes().map((box) => box.disabled)).toEqual([true, false]);
  // The one that is left, alone.
  answers.set(deletions, result(bob, "77", "unknown"));
  await press("Delete");
  expect(asked.at(-1)?.body).toEqual({
    notes: [{ connection: bob.id, id: "77" }],
  });
  expect(dialog()?.textContent).toContain("You can safely try again.");
  expect(dialog()?.textContent).not.toContain("was not deleted");
  await press("Close");
  expect(text()).toContain("It was deleted.");
  expect(text()).toContain("a copy");
});

test("the reader chooses which of the others go", async () => {
  await open(thread(own, copy));
  answers.set(copies(alice, "n1"), together());
  await act(async () =>
    document.querySelector<HTMLButtonElement>("button.bad-button")?.click(),
  );
  await act(async () => boxes()[1]?.click());
  answers.set(deletions, result(alice, "n1", "deleted"));
  await press("Delete");
  expect(asked.at(-1)?.body).toEqual({
    notes: [{ connection: alice.id, id: "n1" }],
  });
  expect(dialog()).toBeNull();
  expect(text()).toContain("a copy");
});

test("what its server does not show is not deleted", async () => {
  await open(thread(own));
  answers.set(copies(alice, "n1"), together("The server is down."));
  await click("Delete");
  expect(dialog()?.textContent).toContain("The server is down.");
  expect(boxes().map((box) => [box.checked, box.disabled])).toEqual([
    [true, true],
    [false, true],
  ]);
  answers.set(deletions, result(alice, "n1", "deleted"));
  await press("Delete");
  expect(asked.at(-1)?.body).toEqual({
    notes: [{ connection: alice.id, id: "n1" }],
  });
});

test("nothing can be deleted before the original is known", async () => {
  await open(thread(copy));
  answers.set(copies(alice, "n2"), refusal("not_own_note", 403));
  await click("Delete");
  expect(dialog()?.textContent).toContain("Because of not_own_note.");
  expect(has("Try again")).toBe(true);
  expect(() => find("Delete", dialog() as Element)).toThrow();
});

test("an account that cannot be used does not delete", async () => {
  bob.state = "invalid";
  await open(thread(copy));
  expect(has("Delete")).toBe(false);
});

test("the address of a note says which account has written it", () => {
  const all = [alice, bob];
  const from = (uri: string, username = "bob") =>
    writerOf(
      { ...copy, author: { ...copy.author, username }, uri },
      alice,
      all,
    );
  expect(from("http://localhost:3000/users/bob/statuses/77")).toBe(bob);
  expect(from("http://localhost:3000/ap/users/1/statuses/77")).toBeNull();
  expect(
    writerOf(
      { ...copy, uri: "http://localhost:3000/ap/users/1/statuses/77" },
      alice,
      [{ ...bob, userId: "1" }],
    )?.id,
  ).toBe(bob.id);
  expect(from("http://localhost:3000/notes/abc")).toBe(bob);
  expect(from("http://localhost:3000/notes/abc", "eve")).toBeNull();
  expect(from("http://localhost:3000/users/eve/statuses/77")).toBeNull();
  expect(from("http://x.example/users/bob/statuses/77")).toBeNull();
  expect(
    from("http://localhost:3000/users/bob/statuses/77/activity"),
  ).toBeNull();
  expect(from("tag:x")).toBeNull();
  expect(writerOf({ ...own, author: copy.author }, alice, all)).toBeNull();
  // The same note, as both servers name it.
  expect(nameOn(copy, alice)).toBe("localhost:3000 77");
  expect(nameOn({ ...own, id: "77" }, bob)).toBe("localhost:3000 77");
});
