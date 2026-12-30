// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { accountStorage } from "../src/accounts";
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
  describeFile,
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

test("a reply begins with the names, and what is there counts", async () => {
  await open(about({}));
  expect(field("Text").value).toBe("@bob @eve@far.example ");
  // They are text and nothing else. Nobody has written anything yet.
  expect(has("Remove @bob")).toBe(false);
  expect(find(button)).toHaveProperty("disabled", true);
  // The names of users count without their hosts.
  expect(text()).toContain("10 of 500 characters");
  await type("Text", "@bob hello");
  expect(text()).not.toContain("will not be told");
  await type("Text", "hello @eve@far.example");
  expect(text()).toContain("@bob will not be told of this reply");
  await send();
  expect(sent()[0]).toMatchObject({
    text: "hello @eve@far.example",
    visibility: "public",
    recipientIds: [],
    replyId: "n1",
  });
});

test("a private reply goes to the list, and the text agrees with it", async () => {
  await open(
    about({ visibilities: ["specified"] }, { visibility: "specified" }),
  );
  expect(field("Text").value).toBe("@bob @eve@far.example ");
  await type("Text", "@bob @eve@far.example hello @eve@far.example");
  await click("Remove @eve@far.example");
  // Only the names in front are mikao's. The other one is told of.
  expect(field("Text").value).toBe("@bob hello @eve@far.example");
  expect(text()).toContain("The post also names @eve@far.example");
  expect(text()).toContain(
    "If this user exists, it cannot be posted like this.",
  );
  await type("Text", "hello");
  expect(text()).not.toContain("also names");
  // Whoever is on the list gets it, whatever the text says.
  await send();
  expect(sent()[0]).toMatchObject({ text: "hello", recipientIds: ["7"] });
});

test("a name that is typed into a private post can be added", async () => {
  await open(compose());
  await type("Who can see it", "specified");
  expect(text()).toContain("Nobody but you will see it.");
  await type("Text", "@Alice says to @dave and @Dave: mail me@example.com");
  expect(text()).toContain("The post also names @dave, who is not among");
  answers.set(`GET ${api}/recipients?name=%40dave`, json(user("9", "dave")));
  await click("Send it to this user, too");
  expect(text()).not.toContain("also names");
  expect(has("Remove @dave")).toBe(true);
  // The server does not look for names there.
  await check("Content warning");
  await type("Content warning", "about @eve");
  expect(text()).not.toContain("also names");
  await send();
  expect(sent()[0]).toMatchObject({ recipientIds: ["9"] });
});

test("a reply made private goes only to those whom it still names", async () => {
  await open(about({}));
  await type("Text", "@eve@far.example between us");
  await type("Who can see it", "specified");
  expect(has("Remove @bob")).toBe(false);
  expect(has("Remove @eve@far.example")).toBe(true);
  await type("Who can see it", "public");
  expect(has("Remove @eve@far.example")).toBe(false);
  await type("Text", "@bob @eve@far.example for both");
  await type("Who can see it", "specified");
  await send();
  expect(sent()[0]).toMatchObject({
    visibility: "specified",
    recipientIds: ["7", "8"],
  });
});

/** A draft as mikao kept it before the names were in the text. */
const old = {
  key: "k".repeat(36),
  sentAt: null,
  unknown: false,
  scheduled: false,
  text: "hello",
  cw: null,
  visibility: "public",
  recipients: [{ id: "8", username: "eve", host: "far.example" }],
  localOnly: false,
  files: [],
  poll: null,
  schedule: null,
};
const keep = (draft: object) =>
  accountStorage(account).set("draft:reply:n1", JSON.stringify(draft));

test("an older draft gets its names once, and one that was sent none", async () => {
  // The browser keeps drafts only for the reader whom it knows.
  await open(compose());
  keep(old);
  for (let i = 0; i < 2; i++) {
    await open(about({}));
    expect(field("Text").value).toBe("@eve@far.example hello");
  }
  await send();
  expect(sent()[0]).toMatchObject({
    text: "@eve@far.example hello",
    recipientIds: [],
  });

  // The key of this one stands for what was sent.
  keep({ ...old, sentAt: Date.now() });
  await open(about({}));
  expect(field("Text").value).toBe("hello");
  expect(text()).toContain("mikao writes their names in front of the text");
  await send();
  expect(sent()[1]).toMatchObject({ text: "hello", recipientIds: ["8"] });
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
  await click("Edit a.png");
  expect(document.querySelectorAll("dialog .switch")).toHaveLength(0);
  await click("Done");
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
  await describeFile("a.png", "x");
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
  await describeFile("a.png", " ");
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

test("a scheduled post keeps its language and its mark, and has names", async () => {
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
    post: { ...scheduled.post, text: "@bob hello", recipientIds: [] },
    recipients: [],
  });
});
