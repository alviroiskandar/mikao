// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { content } from "../samples/content.gen";
import { noteWith, refTo } from "../samples/notes";
import { App } from "../src/App";
import { Content, splitAtFormulas } from "../src/notes/Content";
import type {
  ContentNode,
  HeldBack,
  Note,
  NoteThread,
  Notification,
  Page,
  Permission,
  Profile,
  Replies,
  View,
} from "../src/pagedata.gen";
import { render } from "../src/renderer/render";
import {
  accounts,
  bobOf,
  noWriting,
  profileWith,
  reader,
  relation,
} from "./pages";

// Pages of an account with which mikao cannot write and that has no stream, with
// the words of another server.

const base = "/a/alice@social.example";
const alice = {
  ...(accounts[0] as View["accounts"][0]),
  address: "alice@social.example",
  can: { ...noWriting, live: false },
};
const viewOf = (page: Page): View => ({
  theme: "system",
  user: reader("alice"),
  page,
  account: alice,
  accounts: [alice],
});
const post = (changes: Partial<Note>) =>
  noteWith({
    text: "x",
    content: [{ kind: "paragraph", in: [{ kind: "text", text: "x" }] }],
    accepts: "likes",
    ...changes,
  });
const timeline = (items: Note[], more = {}): Page => ({
  name: "timeline",
  data: {
    name: "home",
    notes: { items, next: null, newer: null, ...more },
    first: true,
  },
});
const thread = (changes: Partial<NoteThread["thread"]>): Page => ({
  name: "note",
  data: {
    thread: {
      note: post({ id: "1" }),
      ancestors: [],
      replies: { items: [], next: null },
      ...changes,
    },
    first: true,
  },
});

let root: Root;
const asked = vi.fn();
const text = () => document.querySelector("main")?.textContent ?? "";
const buttons = () =>
  [...document.querySelectorAll("main button")].map((b) => b.textContent);

async function open(page: Page) {
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () =>
    root.render(<App view={viewOf(page)} leave={() => {}} counts live />),
  );
}
async function click(name: string) {
  const button = [...document.querySelectorAll("button")].find(
    ({ textContent }) => textContent?.startsWith(name),
  );
  if (button === undefined) throw new Error(`no button "${name}"`);
  await act(async () => button.click());
}

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", async (url: string) => {
    asked(url);
    return Response.json({ accounts: [], items: {} });
  });
  vi.stubGlobal(
    "WebSocket",
    class {
      constructor(url: URL) {
        asked(String(url));
      }
    },
  );
  // jsdom has no dialogs.
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  document.body.innerHTML = "<div></div>";
});
afterEach(async () => {
  await act(async () => root?.unmount());
  // The numbers of notifications, and photos, but no stream.
  for (const [url] of asked.mock.calls) {
    expect([
      "/api/v1/me/unread-notifications",
      "/api/v1/accounts/alice@social.example/photos?ids=2",
    ]).toContain(url);
  }
  vi.unstubAllGlobals();
  asked.mockReset();
});

test("formulas in posts can have line breaks and be wrong", () => {
  const html = (...nodes: ContentNode[]) =>
    renderToString(<Content nodes={nodes} emojis={{}} />);
  const words = (text: string): ContentNode => ({ kind: "text", text });
  expect(html(words("a \\[x +"), { kind: "break" }, words("y\\] b"))).toMatch(
    /a <span class="formula formula-block".*<mi>y<\/mi>.* b<\/div>$/,
  );
  // It is no paragraph of its own, which a paragraph could not contain.
  expect(html({ kind: "paragraph", in: [words("\\[x\\]")] })).not.toMatch(
    /<p[^>]*>.*<(div|pre|p)/,
  );
  for (const text of ["\\(\\oops\\)", "\\(^o^)/", "\\[x", "costs $1 or $2"]) {
    expect(html(words(text))).toBe(html(words(text)).replace(/<math/, ""));
    expect(html(words(text))).toContain(text);
  }
  expect(html({ kind: "code", text: "\\(x\\)" })).not.toContain("<math");
});

test("a text is split at its formulas, and soon", () => {
  const expression = /(\\\(.+?\\\)|\\\[.+?\\\])/gs;
  const pieces = ["\\(", "\\)", "\\[", "\\]", "\\", "(", "]", "a", "\n"];
  let seed = 1;
  for (let run = 0; run < 5000; run++) {
    let text = "";
    for (let left = run % 12; left >= 0; left--) {
      seed = (seed * 48271) % 2147483647;
      text += pieces[seed % pieces.length];
    }
    expect(splitAtFormulas(text)).toEqual(text.split(expression));
  }
  // The expression takes seconds for each of these.
  const start = process.cpuUsage();
  for (const mark of ["\\(", "\\(\\[", "\\\\(", "\\[\\)", "\\(\\\\"]) {
    const text = mark.repeat(400_000 / mark.length);
    expect(splitAtFormulas(text).join("") === text).toBe(true);
  }
  expect(process.cpuUsage(start).user / 1000).toBeLessThan(1000);
});

test("offers nothing that is not possible yet", async () => {
  await open(
    timeline([
      post({
        reactions: [
          { reaction: "\u2764", url: "", count: 2, mine: true, usable: true },
        ],
      }),
      post({
        id: "n2",
        hasPoll: true,
        poll: {
          multiple: false,
          expiresAt: null,
          choices: [{ text: "Yes", votes: 1, mine: false }],
        },
      }),
    ]),
  );
  const labels = (navigation: string) =>
    [...document.querySelectorAll(`nav[aria-label="${navigation}"] a`)].map(
      (link) => link.textContent?.trim(),
    );
  expect(labels("This account")).toEqual([
    "Timelines",
    "Notifications",
    "Profile",
  ]);
  expect(labels("Timelines")).toEqual(["Home", "Local", "Federated"]);
  expect(buttons()).toEqual([]);
  expect(text()).not.toMatch(/Reply|Boost|Renote|Quote|Like|Vote|note/);
  expect(document.querySelector("[aria-label=Favourites]")).not.toBeNull();
  expect(text()).toContain("The server keeps only the newest posts");
});

test("a profile shows its texts, and who asks to follow the account", async () => {
  const profile: Profile = profileWith({
    relation: { ...relation, requests: true },
    address: "bob@example.com",
    description: "x",
    content: content.ordinary,
    fields: [
      {
        name: "**Web**",
        value: "x",
        content: content.links,
        verifiedAt: "2026-12-01T00:00:00Z",
      },
    ],
  });
  const data = {
    profile,
    notes: { items: [], next: null, newer: null },
    withReplies: false,
    first: true,
  };
  await open({ name: "user-profile", data });
  expect(buttons()).toEqual(["Accept", "Reject", "Follow"]);
  expect(text()).toContain("On other servers: @bob@example.com");
  expect(text()).toContain("**Web**");
  expect(text()).toContain("The page names this user, too, says the server");
  expect(text()).toContain("Posts (2)");
  await act(async () => root.unmount());
  await open({
    name: "user-profile",
    data: { ...data, profile: { ...profile, self: true, relation: null } },
  });
  expect(text()).not.toContain("follow this account");
});

const profileOf = (changes: Partial<Profile>): Page => ({
  name: "user-profile",
  data: {
    profile: profileWith(changes),
    notes: { items: [], next: null, newer: null },
    withReplies: false,
    first: true,
  },
});

test("nothing is offered that the server refuses in any case", async () => {
  for (const [changes, says] of [
    [{ moved: true }, "has moved to another account"],
    [
      {
        user: bobOf("bad.example"),
        relation: { ...relation, serverBlocked: true },
      },
      "This account blocks all of bad.example.",
    ],
    [{ relation: { ...relation, blocked: true } }, "They block this account."],
  ] as [Partial<Profile>, string][]) {
    await open(profileOf(changes));
    expect(text()).toContain(says);
    expect(buttons()).toEqual([]);
    await act(async () => root.unmount());
    document.body.innerHTML = "<div></div>";
  }
  // One can still stop to follow somebody who has moved.
  await open(
    profileOf({ moved: true, relation: { ...relation, following: true } }),
  );
  expect(buttons()).toEqual(["Unfollow"]);
  await click("Unfollow");
  expect(document.body.textContent).toContain("no longer gets their posts");
});

test("what a token of before does not allow leads to a new approval", async () => {
  const old = {
    ...alice,
    lacks: ["read:notifications", "write:following"] as Permission[],
  };
  const leads = () =>
    [...document.querySelectorAll("main .notice a, main p a")].filter(
      (a) => a.getAttribute("href") === "/settings/connections",
    ).length;
  const requests = { items: [{ user: bobOf() }], next: null };
  for (const [page, says] of [
    [profileOf({}), "To follow or unfollow, mikao needs your approval"],
    [
      { name: "follow-requests", data: { requests, first: true } },
      "To answer, mikao needs your approval",
    ],
    [
      {
        name: "server-problem",
        data: { code: "approval_needed", message: "Ask.", retryAt: null },
      },
      "Your approval is neededAsk.",
    ],
  ] as [Page, string][]) {
    root = createRoot(document.body.firstElementChild as Element);
    await act(async () =>
      root.render(
        <App
          view={{ ...viewOf(page), account: old, accounts: [old] }}
          leave={() => {}}
          counts
          live
        />,
      ),
    );
    expect(text()).toContain(says);
    expect(text()).not.toContain("mikao itself works");
    expect(leads()).toBe(1);
    expect(buttons()).toEqual([]);
    await act(async () => root.unmount());
    document.body.innerHTML = "<div></div>";
  }
  // mikao knows that there is no number.
  expect(asked).not.toHaveBeenCalled();
});

const notificationsWith = (
  items: Notification[],
  heldBack: HeldBack | undefined,
): Page => ({
  name: "notifications",
  data: {
    first: true,
    notifications: {
      items,
      next: null,
      newest: items[0]?.id ?? null,
      unread: 0,
      followRequests: false,
      ...(heldBack && { heldBack }),
    },
  },
});
const happened = (
  type: Notification["type"],
  more: Partial<Notification>,
): Notification => ({
  id: type,
  createdAt: "2026-12-28T08:00:00Z",
  type,
  misskeyType: type,
  by: [{ user: bobOf(), reaction: "", reactionUrl: "" }],
  note: null,
  subject: "",
  text: "",
  ...more,
});

test("notifications have the words of the server", async () => {
  const heart = { user: bobOf(), reaction: "\u2764", reactionUrl: "" };
  await open(
    notificationsWith(
      [
        happened("reaction", { by: [heart] }),
        happened("renote", {}),
        happened("note", {}),
        happened("moderationWarning", {
          by: [],
          // A name that every object has.
          subject: "constructor",
          text: "<b>Stop</b>",
          url: "javascript:alert(1)",
        }),
        happened("collected", { subject: "C", url: "https://x.example/c" }),
        happened("mention", {
          id: "hidden",
          note: noteWith({
            id: "2",
            content: [],
            filtered: { by: ["No"], hidden: true },
          }),
        }),
      ],
      undefined,
    ),
  );
  expect(text()).toContain("Bob  favourited your post");
  expect(text()).not.toContain("\u2764");
  expect(text()).toContain("Bob  boosted your post");
  expect(text()).toContain("Bob  posted ");
  expect(text()).toContain("given you a warning.");
  expect(text()).toContain("<b>Stop</b>");
  expect(text()).toContain("your filter No hides this post.");
  expect(document.querySelector('main [href^="javascript"]')).toBeNull();
  expect(text()).toContain("Open on x.example");
  expect(text()).not.toContain("hold");
});

test.each([
  [2, 5, "holds back 5 notifications from 2 users"],
  [1, 1, "holds back 1 notification from 1 user,"],
  [0, 0, "also holds back other kinds, such as follows and favourites"],
  [null, null, "did not say whether it holds notifications back"],
])(
  "says that the server holds back what %s users did",
  async (users, notifications, says) => {
    const url = "https://social.example/notifications/requests";
    await open(
      notificationsWith([], { users, notifications, others: users === 0, url }),
    );
    expect(text()).toContain(says);
    expect(document.querySelector(`main a[href="${url}"]`)).not.toBeNull();
  },
);

test("nothing is said if the server holds nothing back", async () => {
  const url = "https://social.example/notifications/requests";
  const none = { users: 0, notifications: 0, others: false, url };
  await open(notificationsWith([], none));
  expect(text()).not.toMatch(/holds? /);
  expect(document.querySelector("main .notice")).toBeNull();
});

test("a filtered post shows on request, and nothing of it before", async () => {
  const secret = post({
    content: [{ kind: "pre", text: "the butler" }],
    filtered: { by: ["Spoilers"], hidden: false },
  });
  await open(timeline([secret, post({ id: "n2", renote: refTo(secret) })]));
  expect(document.body.innerHTML).not.toMatch(/butler|@alice"/);
  expect(text()).toContain("This post matches your filter Spoilers.");
  await click("Show it");
  expect(text().match(/butler/g)).toHaveLength(1);
  await click("Hide it");
  expect(text()).not.toContain("butler");
});

test("a post that a filter hides keeps only its place in a thread", async () => {
  const hidden = noteWith({
    id: "2",
    content: [],
    filtered: { by: ["No"], hidden: true },
  });
  const below = post({ id: "3" });
  await open(
    thread({
      replies: {
        items: [
          {
            note: hidden,
            replies: { items: [{ note: below, replies: null }], next: null },
          },
        ],
        next: null,
      },
    }),
  );
  expect(text()).toContain("your filter No hides this post. Go to it");
  const link = [...document.querySelectorAll("main a")].find(
    ({ textContent }) => textContent === "Go to it",
  );
  expect(link?.getAttribute("href")).toBe(`${base}/notes/2`);
  expect(document.querySelectorAll("article")).toHaveLength(2);
});

test("says what a post does not show", async () => {
  await open(
    timeline(
      [
        post({ quoteState: "pending" }),
        post({ id: "n2", quoteState: "refused", visibility: "specified" }),
        post({ id: "n3", visibility: "home", renotesCount: 1, renoted: true }),
        post({ id: "n4", editedAt: "2026-12-01T09:40:00Z" }),
        // Only a text says that a quote is no boost, and it can be empty.
        post({
          id: "n5",
          text: "",
          content: [],
          renote: refTo(post({ id: "n6" })),
        }),
        noteWith({ id: "n7", renote: refTo(post({ id: "n8" })) }),
      ],
      { preparing: true },
    ),
  );
  expect(text()).toContain("whose author has not agreed to that yet");
  expect(text()).toContain("whose author does not agree");
  expect(text()).toContain("Private mention");
  expect(text()).toContain("Quiet public");
  expect(text()).toContain("1 boost (one is yours)");
  expect(text()).toContain("(edited ");
  expect(text()).toContain("still putting this timeline together");
  expect(text().match(/ boosted /g)).toHaveLength(1);
});

test("a timeline that is not ready is not called empty", async () => {
  await open(timeline([], { preparing: true }));
  expect(text()).toContain("still putting this timeline together");
  expect(text()).not.toMatch(/There are no|keeps only/);
});

test("a thread that is too long leads to its server", async () => {
  await open(
    thread({
      note: post({ url: "https://social.example/@a/1" }),
      tooLong: true,
    }),
  );
  expect(text()).toContain(
    "too long for mikao to read it. Open it on social.example",
  );
  expect(text()).not.toContain("There are no replies");
});

test("a reply to what is not to be seen says so", async () => {
  const to = (id: string) => ({ id, deleted: false, note: null });
  await open(
    thread({
      replies: {
        items: [
          { note: post({ id: "2", reply: to("1") }), replies: null },
          { note: post({ id: "3", reply: to("9") }), replies: null },
        ],
        next: null,
      },
    }),
  );
  expect(text().match(/Show the post this replies to/g)).toHaveLength(1);
});

test("what is not possible is no problem of the server", async () => {
  const data = {
    code: "not_supported",
    message: "Only reading.",
    retryAt: null,
  };
  await open({ name: "server-problem", data });
  expect(text()).toContain("Not possible yetOnly reading.");
  expect(text()).not.toContain("mikao itself works");
});

test("titles have the words of the server", () => {
  const { head } = render(viewOf(thread({})));
  expect(head.title).toBe("alice@social.example: Post by @alice - mikao");
});

const html = (nodes: ContentNode[], emojis = {}) =>
  renderToString(<Content nodes={nodes} emojis={emojis} />);

test("a text shows its links, mentions and emoji", () => {
  const shown = html(content.ordinary, { cat: "https://media.example/c.png" });
  expect(shown).toContain('href="/users/eve@far.example"');
  expect(shown).toContain("https://example.com/a/long/path");
  expect(shown).toContain('alt=":cat:"');
  // No emoji of that name, and a time.
  expect(shown).toContain(" 12:30:45 :nobody:");
});

test("a link always shows where it leads", () => {
  document.body.innerHTML = html(content.links);
  const links = [...document.querySelectorAll("a")];
  expect(links.length).toBeGreaterThan(3);
  for (const link of links) {
    expect(link.protocol).toBe("https:");
    expect(link.textContent).toContain(`(${link.host})`);
    expect(link.rel).toContain("noreferrer");
  }
  document.body.innerHTML = "<div></div>";
});

/** As many nodes as Go lets through; internal/richtext/richtext.go. */
const largest = (node: ContentNode, block = false): ContentNode[] => {
  const nodes = Array.from({ length: 1500 }, () => node);
  const last: ContentNode = { kind: "cut" };
  return block ? [...nodes, last] : [{ kind: "paragraph", in: nodes }, last];
};
const nested = (depth: number): ContentNode[] =>
  depth === 0
    ? [{ kind: "paragraph", in: [{ kind: "text", text: "x" }] }]
    : [{ kind: "list", in: [{ kind: "item", in: nested(depth - 1) }] }];

test("a page full of hostile posts stays within the renderer's limits", () => {
  const url = `https://media.example/${"a".repeat(378)}`;
  const texts = [
    largest({ kind: "link", url: "https://a.example/", text: ":a: x" }),
    largest({ kind: "text", text: ":a: ".repeat(8) }),
    largest({ kind: "text", text: ":a:" }).slice(0, 1),
    largest({ kind: "mention", username: "a", host: "b.example" }),
    largest({ kind: "bold", in: [{ kind: "text", text: "x" }] }),
    largest({ kind: "ruby", text: "x", in: [{ kind: "text", text: "x" }] }),
    largest({ kind: "pre", text: "x\n".repeat(16) }, true),
    Array.from({ length: 88 }, () => nested(8)).flat(),
  ];
  const emojis = { a: url };
  const hostile = (i: number) => {
    const content = texts[i % texts.length] ?? [];
    const inner = post({ id: `r${i}`, content, emojis, cw: null });
    return { ...inner, id: `n${i}`, reply: refTo(inner), renote: refTo(inner) };
  };
  let used = 0;
  const next = () => hostile(used++);
  const replies = (length: number, more: number): Replies => ({
    items: Array.from({ length }, (_, i) => ({
      note: next(),
      replies: i < more ? replies(3, 0) : null,
    })),
    next: "x",
  });
  const pages = [
    timeline(Array.from({ length: 30 }, (_, i) => hostile(i))),
    ...texts.map((content, i) =>
      thread({
        note: post({ content, emojis }),
        ancestors: Array.from({ length: 10 }, (_, j) => hostile(i + j)),
        replies: replies(20, 5),
      }),
    ),
  ];
  // As in notes.test.tsx, for React's development build.
  for (const page of pages) {
    let best = Number.POSITIVE_INFINITY;
    for (let run = 0; run < 5 && best > 800; run++) {
      const start = process.cpuUsage();
      const { html } = render(viewOf(page));
      best = Math.min(best, process.cpuUsage(start).user / 1000);
      expect(Buffer.byteLength(html)).toBeLessThan(8 << 20);
    }
    expect(best).toBeLessThan(800);
  }
}, 60_000);

test("nodes that nobody knows do no harm", () => {
  const bad = [
    { kind: "script", text: "alert(1)" },
    { kind: "link", url: "javascript:alert(1)", text: "x" },
    { kind: "paragraph" },
  ] as unknown as ContentNode[];
  expect(html(bad)).not.toMatch(/script|href/);
});

test("Misskey's markup in a post is only text", () => {
  const shown = html(content.markup);
  expect(shown).toContain("**not bold** $[x2 not large] &lt;b&gt;");
  expect(shown).not.toMatch(/<(b|blockquote|code|a)\b/);
});
