// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import type {
  Account,
  Composer,
  Page,
  ScheduledPost,
  Target,
} from "../src/pagedata.gen";
import { limits, reader, withPosts } from "./pages";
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
  open as openAs,
  setUp,
  tearDown,
  text,
  type,
} from "./writing";

// The composer for an account on a Mastodon server.

const account: Account = { ...alice, can: withPosts };
const open = (page: Page) => openAs(page, reader("carol"), account);

const composer = (changes: Partial<Composer> = {}): Composer => ({
  ...limits,
  textLimit: 500,
  fileLimit: 9000,
  imageLimit: 10,
  cwLimit: 0,
  urlLength: 23,
  maxFiles: 4,
  maxChoices: 4,
  pollsEnd: true,
  minOpenFor: 300,
  maxOpenFor: 2_629_746,
  localNotes: "leave",
  language: "id",
  target: null,
  ...changes,
});
const compose = (changes: Partial<Composer> = {}): Page => ({
  name: "compose",
  data: { composer: composer(changes) },
});
const user = (id: string, username: string, host = "") => ({
  ...noteWith({}).author,
  id,
  username,
  host,
});
const about = (
  target: Partial<Target>,
  changes: Partial<Composer> = {},
): Page =>
  compose({
    ...changes,
    target: {
      note: noteWith({ id: "n1", author: user("7", "bob") }),
      quote: false,
      visibilities: ["public", "home", "followers", "specified"],
      localOnly: false,
      recipients: [user("7", "bob"), user("8", "eve", "far.example")],
      omitted: 0,
      ...target,
    },
  });

const post = `POST ${api}/notes`;
const button = "Post as alice@misskey.example";
const sent = () =>
  asked
    .filter(({ what }) => what === post)
    .map(({ body }) => (body as { post: Record<string, unknown> }).post);
const send = async () => {
  answers.set(
    post,
    json({ account: "", id: "p1", note: null, warning: "" }, 201),
  );
  await click(button);
};
const check = (label: string) => act(async () => field(label).click());
const attach = (file: File) =>
  act(async () => {
    const input = field("Attach files");
    Object.defineProperty(input, "files", {
      value: [file],
      configurable: true,
    });
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });

beforeEach(setUp);
afterEach(tearDown);

test("a post begins with the settings of the account, which show", async () => {
  await open(compose({ visibility: "followers" }));
  expect(text()).toContain("New post as alice@misskey.example");
  expect(field("Who can see it").value).toBe("followers");
  expect(field("Who can see it").textContent).toContain("Quiet public");
  expect(text()).toContain("Its language is given as Indonesian");
  expect(text()).not.toMatch(/\bnotes?\b/i);
  await type("Text", "hello");
  await send();
  expect(sent()).toEqual([
    {
      text: "hello",
      cw: "",
      visibility: "followers",
      recipientIds: [],
      localOnly: false,
      replyId: "",
      quoteId: "",
      fileIds: [],
      poll: null,
      language: "id",
    },
  ]);
});

test("a reply shows whom it names, and counts the names", async () => {
  await open(about({}));
  expect(text()).toContain("These users are told of it.");
  expect(text()).toContain("@eve@far.example");
  // The names of users count without their hosts.
  expect(text()).toContain("9 of 500 characters");
  await type("Text", "hello @eve@far.example");
  expect(text()).toContain("15 of 500 characters");
  await click("Remove @eve@far.example");
  await send();
  expect(sent()[0]).toMatchObject({
    visibility: "public",
    recipientIds: ["7"],
    replyId: "n1",
  });
});

test("a private mention names exactly those who get it", async () => {
  await open(
    about(
      { visibilities: ["specified"], omitted: 2 },
      { visibility: "specified" },
    ),
  );
  expect(text()).toContain("It goes to these users and to nobody else.");
  expect(text()).toContain("2 more whom the other post names are left out.");
  await click("Remove @bob");
  await click("Remove @eve@far.example");
  expect(text()).toContain("Replies to a post by @bob.");
  expect(text()).not.toContain("Goes to");
  expect(text()).toContain("Nobody but you will see it.");
  await type("Text", "hello");
  await send();
  expect(sent()[0]).toMatchObject({ recipientIds: [] });
});

test("only a direct quote names the author", async () => {
  const note = noteWith({
    id: "n1",
    author: user("7", "bob"),
    quotable: "asks",
  });
  await open(about({ quote: true, note, recipients: [user("7", "bob")] }));
  expect(text()).toContain("only once its author has agreed");
  await type("Who can see it", "followers");
  expect(text()).toContain("is told of yours, and can read it in any case");
  await type("Who can see it", "public");
  expect(has("Remove @bob")).toBe(false);
  await type("Text", "a");
  await send();
  expect(sent()[0]).toMatchObject({ quoteId: "n1", recipientIds: [] });
  await type("Text", "b");
  await type("Who can see it", "specified");
  expect(text()).not.toContain("in any case");
  await send();
  expect(sent()[1]).toMatchObject({ recipientIds: ["7"] });
});

test("the content warning counts, and every poll ends", async () => {
  await open(compose({ textLimit: 10 }));
  await check("Content warning");
  const warning = document.querySelector<HTMLInputElement>("input[required]");
  expect(warning?.maxLength).toBe(-1);
  await type("Content warning", "careful");
  await type("Text", "abc");
  expect(find(button)).toHaveProperty("disabled", false);
  await type("Text", "abcd");
  expect(find(button)).toHaveProperty("disabled", true);
  await type("Text", "abc");
  await check("Poll");
  const options = [...field("Open for").querySelectorAll("option")];
  expect(options.map(({ value }) => Number(value))).toEqual([
    300, 1800, 3600, 21600, 86400, 259200, 604800, 2592000,
  ]);
  await type("Choice 1", "a");
  await type("Choice 2", "b");
  await send();
  expect(sent()[0]).toMatchObject({
    poll: { choices: ["a", "b"], multiple: false, openFor: 86400 },
  });
});

const hour = 60 * 60 * 1000;
const file = (left: number) => ({
  id: "f1",
  name: "",
  type: "image/png",
  size: 1,
  url: "",
  thumbnailUrl: "",
  description: "",
  sensitive: false,
  width: 0,
  height: 0,
  keptUntil: new Date(Date.now() + left * hour).toISOString(),
});
/** Answers each upload at once. */
class Upload {
  static answer: unknown;
  upload = {};
  status = 201;
  responseText = "";
  onload = () => {};
  open() {}
  setRequestHeader() {}
  abort() {}
  send() {
    this.responseText = JSON.stringify(Upload.answer);
    this.onload();
  }
}

test("files have one mark for all, and a time that is not too late", async () => {
  vi.stubGlobal("XMLHttpRequest", Upload);
  Upload.answer = { ...file(24), name: "a.png" };
  await open(compose({ sensitive: true }));
  await attach(new File(["much too large"], "a.png", { type: "image/png" }));
  expect(text()).toContain("The file is larger than");
  await click("Remove a.png");
  await attach(new File(["small"], "a.png", { type: "image/png" }));
  expect(field("The files are sensitive").checked).toBe(true);
  expect(document.querySelectorAll(".attachment .switch")).toHaveLength(0);
  expect(find("Remove a.png").title).toContain("deletes it");

  await check("Post it later");
  expect(text()).toContain("The latest possible time is");
  const two = (n: number) => String(n).padStart(2, "0");
  const at = new Date(Date.now() + 24 * hour);
  const local = `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}T${two(at.getHours())}:${two(at.getMinutes())}`;
  await type("Time", local);
  await click("Schedule as alice@misskey.example");
  expect(text()).toContain("will have deleted the files by then");
  expect(asked).toHaveLength(0);

  await check("Post it later");
  answers.set(`PUT ${api}/files/f1`, json({ ...file(24), description: "x" }));
  await type("Description", "x");
  await send();
  expect(sent()[0]).toMatchObject({ fileIds: ["f1"], sensitive: true });
});

test("a file is described once, also if the server takes it otherwise", async () => {
  vi.stubGlobal("XMLHttpRequest", Upload);
  Upload.answer = { ...file(24), name: "a.png" };
  await open(compose());
  await attach(new File(["a"], "a.png"));
  await type("Text", "hello");
  // mikao takes a blank description for none.
  await type("Description", " ");
  const describing = `PUT ${api}/files/f1`;
  answers.set(describing, json(file(24)));
  const lost = { code: "unreachable", message: "No answer." };
  answers.set(post, json({ error: lost }, 502));
  await click(button);
  expect(text()).toContain("There was no answer when this was sent");
  // The post has the file by now.
  const gone = { code: "file_gone", message: "Gone." };
  answers.set(describing, json({ error: gone }, 409));
  await send();
  expect(asked.filter(({ what }) => what === describing)).toHaveLength(1);
  expect(sent()).toHaveLength(2);
});

test("a draft says that the server has deleted its file", async () => {
  Upload.answer = { ...file(-1), name: "old.png" };
  vi.stubGlobal("XMLHttpRequest", Upload);
  await open(compose());
  await attach(new File(["a"], "old.png"));
  expect(text()).toContain("so it has deleted old.png by now");
});

test("a scheduled post keeps its language and its mark", async () => {
  const scheduled: ScheduledPost = {
    id: "s1",
    account: "",
    state: "pending",
    at: new Date(Date.now() + 5 * hour).toISOString(),
    version: 3,
    post: {
      text: "hello",
      cw: "",
      visibility: "public",
      recipientIds: ["7"],
      localOnly: false,
      replyId: "n1",
      quoteId: "",
      fileIds: ["f1"],
      poll: null,
      sensitive: true,
      language: "de",
    },
    files: [{ id: "f1", name: "a.png", description: "", sensitive: false }],
    recipients: [{ id: "7", username: "bob", host: "" }],
    problem: null,
    retryAt: null,
    noteId: "",
    createdAt: "2026-12-29T00:00:00Z",
    changedAt: "2026-12-29T00:00:00Z",
    ownText: false,
    together: [],
  };
  const target = (about({}) as { data: { composer: Composer } }).data.composer
    .target;
  await open({
    name: "edit-scheduled",
    data: {
      post: scheduled,
      composer: composer({ target }),
      gone: false,
      all: false,
    },
  });
  expect(text()).toContain("Its language is given as German.");
  const path = `PUT ${api}/scheduled/s1`;
  answers.set(path, () => new Promise(() => {}));
  await click("Save as alice@misskey.example");
  expect(asked[0]?.body).toMatchObject({
    version: 3,
    post: { ...scheduled.post },
    recipients: scheduled.recipients,
  });
});
