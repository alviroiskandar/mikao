// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { noteWith } from "../samples/notes";
import { AccountsContext, accountStorage } from "../src/accounts";
import { Composer as ComposerForm } from "../src/notes/Composer";
import type {
  Composer,
  Page,
  Posted,
  Target,
  Visibility,
} from "../src/pagedata.gen";
import { limits, reader } from "./pages";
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
  leave,
  open,
  refusal,
  setUp,
  tearDown,
  text,
  type,
} from "./writing";

const compose = (changes: Partial<Composer> = {}): Page => ({
  name: "compose",
  data: {
    composer: {
      textLimit: 20,
      fileLimit: 1000,
      ...limits,
      target: null,
      ...changes,
    },
  },
});
const about = (
  changes: Partial<Target>,
  server: Partial<Composer> = {},
): Page =>
  compose({
    visibility: (changes.visibilities ?? ["home"])[0] as Visibility,
    ...server,
    target: {
      note: noteWith({ id: "n1", text: "other" }),
      quote: false,
      visibilities: ["home", "followers", "specified"] as Visibility[],
      localOnly: false,
      recipients: [],
      omitted: 0,
      ...changes,
    },
  });
const posted: Posted = {
  account: "alice@misskey.example",
  id: "p1",
  note: null,
  warning: "",
};
const post = `POST ${api}/notes`;
const button = "Post as alice@misskey.example";

interface Sent {
  key: string;
  post: { text: string; [name: string]: unknown };
}
const sent = () =>
  asked.filter(({ what }) => what === post).map(({ body }) => body as Sent);
const draft = () => accountStorage(alice).get("draft");
const leaving = () =>
  !dispatchEvent(new Event("beforeunload", { cancelable: true }));

beforeEach(setUp);
afterEach(tearDown);

test("a note is posted from the account that the composer names", async () => {
  await open(compose());
  expect(text()).toContain("New note as alice@misskey.example");
  expect(find(button)).toHaveProperty("disabled", true);
  expect(leaving()).toBe(false);
  await type("Text", "hello");
  expect(leaving()).toBe(true);
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()).toEqual([
    {
      key: expect.stringMatching(/^[0-9a-f-]{36}$/),
      post: {
        text: "hello",
        cw: "",
        visibility: "public",
        recipientIds: [],
        localOnly: false,
        replyId: "",
        quoteId: "",
        fileIds: [],
        poll: null,
      },
    },
  ]);
  expect(text()).toContain("Posted as alice@misskey.example.");
  expect(find("Show it").getAttribute("href")).toBe(
    "/a/alice@misskey.example/notes/p1",
  );
  expect(field("Text").value).toBe("");
  expect(draft()).toBeNull();
  expect(leaving()).toBe(false);

  // The next one is another note.
  await type("Text", "hello");
  await click(button);
  expect(sent()[1]?.key).not.toBe(sent()[0]?.key);
});

test("composers side by side have fields of their own", async () => {
  await tearDown();
  document.body.innerHTML = "<div></div>";
  const root = createRoot(document.body.firstElementChild as Element);
  const page = compose() as { data: { composer: Composer } };
  const bob = { ...alice, id: "9", address: "bob@misskey.example" };
  await act(async () =>
    root.render(
      [alice, bob].map((current) => (
        <AccountsContext
          key={current.id}
          value={{ current, all: [alice, bob] }}
        >
          <ComposerForm
            composer={page.data.composer}
            posted={() => {}}
            scheduled={() => {}}
          />
        </AccountsContext>
      )),
    ),
  );
  const forms = [...document.querySelectorAll("form")];
  const fields = forms.map((form) => {
    const label = [...form.querySelectorAll("label")].find(
      ({ textContent }) => textContent === "Text",
    );
    const input = label?.control as HTMLTextAreaElement;
    expect(form.contains(input)).toBe(true);
    const length = document.getElementById(
      input.getAttribute("aria-describedby") ?? "",
    );
    expect(form.contains(length)).toBe(true);
    return input;
  });
  expect(fields).toHaveLength(2);
  expect(fields[0]).not.toBe(fields[1]);
  await act(async () => root.unmount());
});

test("a double click sends once", async () => {
  await open(compose());
  await type("Text", "hello");
  let answer: (response: Response) => void = () => {};
  answers.set(post, () => new Promise((done) => (answer = done)));
  await act(async () => {
    const form = document.querySelector("form");
    for (let i = 0; i < 3; i++) {
      form?.dispatchEvent(
        new Event("submit", { bubbles: true, cancelable: true }),
      );
    }
  });
  expect(sent()).toHaveLength(1);
  // The text cannot change while it is sent.
  expect(field("Text").closest("fieldset")).toHaveProperty("disabled", true);
  await act(async () => answer(Response.json(posted, { status: 201 })));
  expect(text()).toContain("Posted as");
});

test.each([
  ["no answer", () => Promise.reject(new TypeError("failed"))],
  ["a proxy's answer", () => new Response("<h1>Bad gateway", { status: 502 })],
  ["half an answer", () => new Response('{"account":', { status: 201 })],
  ["still sending", refusal("still_sending")],
])("%s: the same note is sent again, also after a reload", async (_, lost) => {
  await open(compose());
  await type("Text", "hello");
  answers.set(post, lost as () => Response);
  await click(button);
  expect(text()).toContain("mikao posts this draft only once");
  await open(compose());
  expect(field("Text").value).toBe("hello");
  expect(text()).toContain("mikao posts this draft only once");
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()).toHaveLength(2);
  expect(sent()[1]).toEqual(sent()[0]);
  expect(text()).toContain("Posted as");
});

test("the draft is marked before it is sent", async () => {
  await open(compose());
  await type("Text", "hello");
  expect(JSON.parse(draft() ?? "")).toMatchObject({ sentAt: null });
  let meanwhile = "";
  answers.set(post, () => {
    meanwhile = draft() ?? "";
    return refusal("rate_limited", 429)();
  });
  await click(button);
  expect(JSON.parse(meanwhile)).toMatchObject({ sentAt: expect.any(Number) });
  // A clear refusal: it is as if nothing had been sent.
  expect(JSON.parse(draft() ?? "")).toMatchObject({ sentAt: null });
  expect(text()).toContain("Because of rate_limited.");
  expect(text()).not.toContain("only once");
});

test.each(["outcome_unknown", "key_used"])(
  "%s: the reader decides, and nothing is sent by itself",
  async (code) => {
    await open(compose());
    await type("Text", "hello");
    answers.set(post, refusal(code, 503));
    await click(button);
    await open(compose()); // It stays so after a reload.
    expect(text()).toContain("This may have been posted or not.");
    expect(has(button)).toBe(false);
    expect(find("your home timeline").getAttribute("href")).toBe(
      "/a/alice@misskey.example/home",
    );
    await act(async () => {
      document
        .querySelector("form")
        ?.dispatchEvent(
          new Event("submit", { bubbles: true, cancelable: true }),
        );
    });
    expect(sent()).toHaveLength(1);

    await click("It was not posted: let me send it again");
    expect(field("Text").value).toBe("hello");
    answers.set(post, json(posted, 201));
    await click(button);
    expect(sent()).toHaveLength(2);
    expect(sent()[1]?.key).not.toBe(sent()[0]?.key);
  },
);

test("a draft that was posted after all can be discarded", async () => {
  await open(compose());
  await type("Text", "hello");
  answers.set(post, refusal("outcome_unknown", 503));
  await click(button);
  await click("It was posted: discard the draft");
  expect(field("Text").value).toBe("");
  expect(draft()).toBeNull();
});

test("mikao forgets keys after some time, so an old draft is unknown", async () => {
  await open(compose());
  await type("Text", "hello");
  answers.set(post, refusal("still_sending"));
  await click(button);
  const old = { ...JSON.parse(draft() ?? ""), sentAt: Date.now() - 7e8 };
  accountStorage(alice).set("draft", JSON.stringify(old));
  await open(compose());
  expect(text()).toContain("This may have been posted or not.");
});

test("a text beyond the limit of the server cannot be sent", async () => {
  await open(compose());
  await type("Text", "\u{1f44d}".repeat(20));
  expect(text()).toContain("20 of 20 characters");
  expect(find(button)).toHaveProperty("disabled", false);
  await type("Text", "a".repeat(21));
  expect(find(button)).toHaveProperty("disabled", true);
  await open(compose({ textLimit: 0 }));
  expect(find(button)).toHaveProperty("disabled", false);
});

test("the limits are those of the server", async () => {
  await open(
    compose({ cwLimit: 7, maxFiles: 2, maxChoices: 3, choiceLimit: 9 }),
  );
  await act(async () => field("Content warning").click());
  const warning = document.querySelector<HTMLInputElement>("input[required]");
  expect(warning?.maxLength).toBe(7);
  await act(async () => field("Poll").click());
  expect(field("Choice 2")).toHaveProperty("maxLength", 9);
  await click("Add a choice");
  expect(has("Add a choice")).toBe(false);
  await choose(...["a", "b", "c"].map((name) => new File([name], name)));
  expect(text()).toContain("A note can have 2 files at most.");
});

test("a reply offers nothing wider than the other note", async () => {
  await open(about({}));
  expect(text()).toContain("Goes to @alice.");
  const options = [...field("Who can see it").querySelectorAll("option")];
  expect(options.map(({ value }) => value)).toEqual([
    "home",
    "followers",
    "specified",
  ]);
  await type("Text", "hello");
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()[0]?.post).toMatchObject({
    visibility: "home",
    replyId: "n1",
    quoteId: "",
  });
});

test("a draft of a reply does not get wider than the note is now", async () => {
  await open(about({}));
  await type("Text", "hello");
  await open(about({ visibilities: ["followers", "specified"] }));
  expect(field("Text").value).toBe("hello");
  expect(field("Who can see it").value).toBe("followers");
  // Each occasion has a draft of its own.
  await open(about({ quote: true }));
  expect(field("Text").value).toBe("");
  await open(compose());
  expect(field("Text").value).toBe("");
});

test("a direct reply names those who get it", async () => {
  const user = (id: string) => ({
    ...noteWith({}).author,
    id,
    username: `name${id}`,
  });
  const [author, vic] = [user("u1"), user("u9")];
  await open(
    about({
      note: noteWith({ id: "n1", visibility: "specified", author }),
      visibilities: ["specified"],
      recipients: [author, vic],
      omitted: 3,
    }),
  );
  expect(text()).toContain("3 more who got the other note");
  // Misskey sends it to the author whatever one does.
  expect(has("Remove @nameu1")).toBe(false);
  await click("Remove @nameu9");
  answers.set(
    `GET ${api}/recipients?name=%40bob%40b.example`,
    json({ ...vic, id: "u5", username: "bob", host: "b.example" }),
  );
  await type("Add a user", "@bob@b.example");
  await click("Add");
  expect(text()).toContain("@bob@b.example");
  await type("Text", "hello");
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()[0]?.post).toMatchObject({
    visibility: "specified",
    recipientIds: ["u1", "u5"],
  });
});

test("a reply begins with the author and whom the note names", async () => {
  const author = {
    ...noteWith({}).author,
    id: "u1",
    username: "bob",
    host: "far.example",
  };
  const text =
    "@alice@misskey.example @eve, @Eve@far.example and @carol@misskey.example: `@code` mail@x.example";
  await open(about({ note: noteWith({ id: "n1", author, text }) }));
  // Without a host, a name is one of the author's server.
  const names = "@bob@far.example @eve@far.example @carol ";
  expect(field("Text").value).toBe(names);
  expect(find(button)).toHaveProperty("disabled", true);
  // Nothing was written yet, so nothing is kept or asked.
  expect(accountStorage(alice).get("draft:reply:n1")).toBeNull();
  await type("Text", "@eve@far.example ");
  expect(accountStorage(alice).get("draft:reply:n1")).toBeNull();
  await type("Text", `${names}hi`);
  await open(
    about({ note: noteWith({ id: "n1", author, text }) }, { textLimit: 100 }),
  );
  expect(field("Text").value).toBe(`${names}hi`);
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()[0]?.post).toMatchObject({
    text: `${names}hi`,
    recipientIds: [],
  });
});

test("not too many are named, and a quote names nobody", async () => {
  const text = Array.from({ length: 30 }, (_, i) => `@u${i}`).join(" ");
  const author = { ...noteWith({}).author, id: "u1", username: "bob" };
  const note = noteWith({ id: "n1", author, text });
  await open(about({ note }));
  expect(field("Text").value.trim().split(" ")).toHaveLength(21);
  expect(document.querySelector("form")?.textContent).toContain(
    "10 more whom the other note names are left out.",
  );
  await open(about({ note, quote: true }));
  expect(field("Text").value).toBe("");
  await open(about({ note: noteWith({ id: "n2", text: "mine" }) }));
  expect(field("Text").value).toBe("");
});

test("a direct reply names only those who get it", async () => {
  const author = { ...noteWith({}).author, id: "u1", username: "bob" };
  const vic = { ...author, id: "u9", username: "vic" };
  await open(
    about({
      note: noteWith({
        id: "n1",
        author,
        visibility: "specified",
        text: "do not tell @mallory@far.example",
      }),
      visibilities: ["specified"],
      recipients: [author, vic],
    }),
  );
  expect(field("Text").value).toBe("@bob @vic ");
  await click("Remove @vic");
  expect(field("Text").value).toBe("@bob ");
  await type("Text", "@bob what about @mallory@far.example");
  expect(document.querySelector("form")?.textContent).toContain(
    "@mallory@far.example, who is not among those who get it. A user of another server may get it all the same.",
  );
});

test("a direct note tells of every name that Misskey finds", async () => {
  await open(compose());
  await type("Who can see it", "specified");
  const form = () => document.querySelector("form")?.textContent;
  for (const text of ["ねえ@eve@far.example", "a/@eve@far.example"]) {
    await type("Text", text);
    expect(form()).toContain("The note also names @eve@far.example, who is");
  }
  await type("Text", "`@eve@far.example` me@far.example");
  expect(form()).not.toContain("also names");
  await act(async () => field("Content warning").click());
  await type("Content warning", "for @ann@far.example");
  await act(async () => field("Poll").click());
  await type("Choice 1", "@bob@far.example");
  expect(form()).toContain("@ann@far.example, @bob@far.example, who are not");
});

test("a reply made direct does not keep names that mikao wrote", async () => {
  const author = { ...noteWith({}).author, id: "u1", username: "bob" };
  const note = noteWith({ id: "n1", author, text: "@eve@far.example ?" });
  await open(about({ note, recipients: [author] }));
  expect(field("Text").value).toBe("@bob @eve@far.example ");
  await type("Text", "@bob @eve@far.example not for @ann@far.example");
  await type("Who can see it", "specified");
  expect(field("Text").value).toBe("@bob not for @ann@far.example");
  // Of one's own names one is told.
  expect(document.querySelector("form")?.textContent).toContain(
    "also names @ann@far.example, who is not",
  );
});

test("whoever was removed does not come back with somebody else", async () => {
  const author = { ...noteWith({}).author, id: "u1", username: "bob" };
  const vic = { ...author, id: "u9", username: "vic" };
  await open(
    about({
      note: noteWith({ id: "n1", author, visibility: "specified" }),
      visibilities: ["specified"],
      recipients: [author, vic],
    }),
  );
  await type("Text", "@bob @vic and @eve");
  let answer: (response: Response) => void = () => {};
  answers.set(
    `GET ${api}/recipients?name=%40eve`,
    () => new Promise((done) => (answer = done)),
  );
  await click("Send it to this user, too");
  await click("Remove @vic");
  const eve = { ...author, id: "u5", username: "eve" };
  await act(async () => answer(Response.json(eve)));
  expect(has("Remove @eve")).toBe(true);
  expect(has("Remove @vic")).toBe(false);
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()[0]?.post).toMatchObject({ recipientIds: ["u1", "u5"] });
});

test("a reply to a channel can be outside of it", async () => {
  const note = noteWith({ id: "n1", channel: "Cooking" });
  await open(about({ note }, { localNotes: "leave" }));
  expect(text()).toContain("Cooking, but this reply will not be in the ch");
  expect(text()).not.toContain("Only on this server");
  expect(field("Who can see it").querySelectorAll("option")).toHaveLength(3);
});

test("a reply in a channel says that everybody can read it", async () => {
  await open(
    about({
      note: noteWith({ id: "n1", channel: "Cooking" }),
      visibilities: ["public"],
      localOnly: true,
    }),
  );
  expect(text()).toContain("in the channel Cooking, where everybody can");
  expect(field("Only on this server")).toMatchObject({
    checked: true,
    disabled: true,
  });
});

const localOnly = "Only on this server";
const leaves = "This server sends every note to other servers too.";

test("a server that keeps no note to itself does not offer to", async () => {
  await open(compose({ localNotes: "leave" }));
  expect(text()).not.toContain(localOnly);
  await open(compose({ localNotes: "unsure" }));
  expect(text()).not.toContain("mikao does not know yet");
  await act(async () => field(localOnly).click());
  expect(text()).toContain("mikao does not know yet");
});

test("a draft that is to stay on the server says that it cannot", async () => {
  await open(compose());
  await type("Text", "hello");
  await act(async () => field(localOnly).click());
  await open(compose({ localNotes: "leave" }));
  expect(text()).toContain(leaves);
  answers.set(post, refusal("local_notes_leave", 422));
  await click(button);
  expect(sent()[0]?.post.localOnly).toBe(true);
  // Only its author can change that.
  await act(async () => field(localOnly).click());
  expect(text()).not.toContain(localOnly);
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()[1]?.post.localOnly).toBe(false);
});

test("a reply that has to stay on such a server cannot be sent", async () => {
  await open(about({ localOnly: true }, { localNotes: "leave" }));
  expect(text()).toContain("so this one cannot be posted");
  expect(field(localOnly)).toHaveProperty("disabled", true);
});

test("a server that shows the note to others is named at once", async () => {
  await open(compose());
  await type("Text", "hello");
  answers.set(post, json({ ...posted, warning: "It does not stay." }, 201));
  await click(button);
  expect(text()).toContain("Show it It does not stay.");
  expect(field("Text").value).toBe("");
});

test("a poll and a content warning", async () => {
  await open(compose());
  await act(async () => field("Content warning").click());
  await act(async () => field("Poll").click());
  await type("Content warning", "careful");
  await type("Choice 1", "a");
  await type("Choice 2", "b");
  await click("Add a choice"); // It stays empty.
  await type("Open for", "86400");
  answers.set(post, json(posted, 201));
  await click(button);
  expect(sent()[0]?.post).toMatchObject({
    cw: "careful",
    poll: { choices: ["a", "b"], multiple: false, openFor: 86400 },
  });
});

test("a logout deletes all drafts, and asks before", async () => {
  answers.set("POST /api/v1/logout", () => new Response(null, { status: 204 }));
  await open(compose());
  await type("Text", "hello");
  accountStorage({ id: "2" }).set("draft:reply:n1", "{}");
  vi.mocked(confirm).mockReturnValueOnce(false);
  await click("Log out");
  expect(asked).toEqual([]);
  expect(draft()).toContain("hello");
  await click("Log out");
  expect(localStorage.length).toBe(0);
  expect(leaving()).toBe(false);
  expect(leave).toHaveBeenCalledWith("/");
  // Not even by the composer, which is still there.
  await type("Text", "hello again");
  expect(localStorage.length).toBe(0);
});

test("a session that ended elsewhere takes the drafts with it", async () => {
  await open(compose());
  await type("Text", "hello");
  // Another tab has logged out. This one must not save the draft again.
  localStorage.clear();
  await type("Text", "hello you");
  expect(localStorage.length).toBe(0);

  answers.set(post, refusal("not_logged_in", 401));
  await click(button);
  expect(text()).toContain("not logged in any more. Nothing was posted.");
  expect(field("Text").value).toBe("hello you");
  expect(localStorage.length).toBe(0);
  expect(leave).not.toHaveBeenCalled();
});

test("a session that ends after a lost answer", async () => {
  await open(compose());
  await type("Text", "hello");
  answers.set(post, () => Promise.reject(new TypeError("lost")));
  await click(button);
  answers.set(post, refusal("not_logged_in", 401));
  await click(button);
  expect(text()).not.toContain("othing was posted");
  expect(text()).toContain("may have been posted when you sent it before");
});

test("drafts end with the session, but not with a failure of mikao", async () => {
  const save = async () => {
    await open(compose());
    await type("Text", "hello");
    expect(draft()).toContain("hello");
  };
  await save();
  await open({ name: "server-error", data: {} }, null);
  expect(draft()).toContain("hello");
  await open({ name: "front", data: {} }, null);
  expect(localStorage.length).toBe(0);
  await save();
  await open({ name: "not-found", data: {} }, reader("mallory"));
  expect(draft()).toBeNull();
});

test("leaving the page with a text asks first", async () => {
  await open(compose());
  await type("Text", "hello");
  vi.mocked(confirm).mockReturnValueOnce(false);
  await click("Timelines");
  expect(asked).toEqual([]);
  expect(location.pathname).toBe("/a/alice@misskey.example/compose");
  answers.set(
    "GET /api/v1/pages/a/alice@misskey.example/home",
    json({
      theme: "system",
      user: reader("carol"),
      page: { name: "front", data: {} },
      account: null,
      accounts: [],
    }),
  );
  await click("Timelines");
  expect(location.pathname).toBe("/a/alice@misskey.example/home");
  expect(draft()).toContain("hello");
});

/** Stands in for the browser's, which reports how far it is. */
class FakeRequest {
  static all: FakeRequest[] = [];
  upload: { onprogress?: (event: object) => void } = {};
  headers: Record<string, string> = {};
  status = 0;
  responseText = "";
  aborted = false;
  file: File | null = null;
  url = "";
  onload = () => {};
  onerror = () => {};
  onabort = () => {};
  onloadend = () => {};
  constructor() {
    FakeRequest.all.push(this);
  }
  open(method: string, url: string) {
    this.url = `${method} ${url}`;
  }
  setRequestHeader(name: string, value: string) {
    this.headers[name] = value;
  }
  send(file: File) {
    this.file = file;
  }
  abort() {
    this.aborted = true;
    this.onabort();
    this.onloadend();
  }
  answer = (status: number, body: unknown) =>
    act(async () => {
      this.status = status;
      this.responseText = JSON.stringify(body);
      this.onload();
      this.onloadend();
    });
}

const choose = (...files: File[]) =>
  act(async () => {
    const input = field("Attach files");
    Object.defineProperty(input, "files", { value: files, configurable: true });
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });

const stored = {
  id: "f1",
  name: "a.png",
  type: "image/png",
  size: 3,
  url: "",
  thumbnailUrl: "",
  description: "",
  sensitive: false,
  width: 0,
  height: 0,
};

test("files are uploaded one by one, described, and posted by their ids", async () => {
  FakeRequest.all = [];
  vi.stubGlobal("XMLHttpRequest", FakeRequest);
  await open(compose());
  await choose(
    new File(["abc"], "写 'a'.png"),
    new File(["d"], "b.png"),
    new File([], "empty"),
    new File(["x".repeat(1001)], "large"),
  );
  expect(text()).toContain("The file is empty.");
  expect(text()).toContain("larger than");
  await click("Remove empty");
  await click("Remove large");
  expect(FakeRequest.all).toHaveLength(1);
  const [first] = FakeRequest.all as [FakeRequest];
  expect(first.url).toBe(`POST ${api}/files`);
  expect(first.headers).toEqual({
    "Mikao-Connection": "1",
    "Content-Type": "application/octet-stream",
    "Content-Disposition":
      "attachment; filename*=UTF-8''%E5%86%99%20%27a%27.png",
  });
  await act(async () => first.upload.onprogress?.({ loaded: 1, total: 4 }));
  expect(text()).toContain("25%");
  expect(find(button)).toHaveProperty("disabled", true);
  expect(leaving()).toBe(true);
  await first.answer(201, stored);

  const second = FakeRequest.all[1] as FakeRequest;
  await click("Cancel b.png");
  expect(second.aborted).toBe(true);
  await describeFile("a.png", "A sun");
  answers.set(`PUT ${api}/files/f1`, json({ ...stored, description: "A sun" }));
  answers.set(post, refusal("file_gone"));
  await click(button);
  expect(text()).toContain("Because of file_gone.");
  answers.set(post, json(posted, 201));
  await click(button);
  // The description is sent once, and before the note.
  expect(asked.map(({ what }) => what)).toEqual([
    `PUT ${api}/files/f1`,
    post,
    post,
  ]);
  expect(asked[0]?.body).toEqual({ description: "A sun", sensitive: false });
  expect(sent()[1]?.post.fileIds).toEqual(["f1"]);
});

test("a description without an answer says nothing about the note", async () => {
  FakeRequest.all = [];
  vi.stubGlobal("XMLHttpRequest", FakeRequest);
  await open(compose());
  await choose(new File(["a"], "a.png"));
  await FakeRequest.all[0]?.answer(201, stored);
  await describeFile("a.png", "A sun");
  answers.set(`PUT ${api}/files/f1`, refusal("outcome_unknown", 503));
  await click(button);
  expect(sent()).toEqual([]);
  expect(text()).toContain("The note was not sent");
  expect(text()).not.toContain("may have been posted");
  expect(text()).not.toContain("only once");
  expect(find(button)).toHaveProperty("disabled", false);
  expect(JSON.parse(draft() ?? "")).toMatchObject({ sentAt: null });
});

test("uploads end with the page, and a failed one can be removed", async () => {
  FakeRequest.all = [];
  vi.stubGlobal("XMLHttpRequest", FakeRequest);
  await open(compose());
  await choose(new File(["a"], "a"), new File(["b"], "b"));
  await FakeRequest.all[0]?.answer(409, {
    error: { code: "drive_full", message: "It is full." },
  });
  expect(text()).toContain("It is full.");
  await click("Remove a");
  await open({ name: "not-found", data: {} });
  expect(FakeRequest.all[1]?.aborted).toBe(true);
});
