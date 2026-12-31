// @vitest-environment jsdom
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { AccountsContext, accountStorage } from "../src/accounts";
import { Composer, type ComposerState } from "../src/notes/Composer";
import type {
  AccountSet,
  CrossOutcome,
  CrossPostResult,
  Page,
  ScheduledPost,
} from "../src/pagedata.gen";
import {
  accounts,
  everything,
  limits,
  reader,
  scheduledWith,
  withPosts,
} from "./pages";
import {
  alice,
  answers,
  asked,
  click,
  field,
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

const bob = accounts[1] as typeof alice;
const scheduledPost = scheduledWith();
const page = {
  name: "compose" as const,
  data: {
    composer: { textLimit: 3000, fileLimit: 1000, ...limits, target: null },
  },
} satisfies Page;
const send = "POST /api/v1/me/crossposts";
const check = `${send}/check`;
const outcomes = `${send}/outcomes`;
const sets = "GET /api/v1/me/account-sets";

const result = (
  { id, address }: typeof alice,
  outcome: CrossOutcome,
  changes: Partial<CrossPostResult> = {},
): CrossPostResult => ({
  connection: id,
  account: address,
  outcome,
  noteId: outcome === "posted" ? "n1" : "",
  warning: "",
  hints: [],
  signs: [],
  scheduled: null,
  problem: null,
  ...changes,
});
const results = (...list: CrossPostResult[]) => json({ results: list });
const because = (code: string) => ({
  problem: { code, message: `Because of ${code}.` },
});

interface Sent {
  post: { text: string; fileIds: string[] };
  targets: { connection: string; key: string; text: string | null }[];
}
const bodies = (what: string) =>
  asked.filter((one) => one.what === what).map(({ body }) => body as Sent);

beforeEach(() => {
  setUp();
  bob.state = "active"; // In other tests, it needs a new token.
  answers.set(sets, json({ items: [] }));
  vi.useFakeTimers({
    // Before the scheduled posts of pages.ts are due.
    now: new Date("2026-12-28T10:00Z"),
    toFake: ["setTimeout", "setInterval", "Date"],
  });
  answers.set(
    check,
    results(result(alice, "not_sent"), result(bob, "not_sent")),
  );
  answers.set(
    `GET /api/v1/accounts/${bob.address}/composer`,
    json({ textLimit: 10, fileLimit: 1000, ...limits, target: null }),
  );
});
afterEach(async () => {
  await tearDown();
  vi.useRealTimers();
});

const wait = (time: number) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(time);
  });

const both = "Post as 2 accounts";

async function write(words: string) {
  await open(page);
  await type("Text", words);
  expect(text()).not.toContain(bob.address);
  await openChoice();
  await act(async () => field(bob.address).click());
}

const rows = () => [
  ...document.querySelectorAll<HTMLElement>(".crosspost-accounts > li"),
];
function row(address: string) {
  const found = rows().find((one) => one.ariaLabel === address);
  if (!found) throw new Error(`no row of ${address}`);
  return found.querySelector(".crosspost-row") as HTMLElement;
}

test("the composer names all accounts before it sends", async () => {
  await write("hello");
  // One line for each account that can be chosen, and no details.
  expect(rows()).toHaveLength(accounts.length - 1);
  expect(row(bob.address).textContent).toBe(bob.displayName + bob.address);
  expect(text()).toContain("everybody can tell that they belong together");
  answers.set(send, results(result(alice, "posted"), result(bob, "posted")));
  await click(both);
  const [{ post, targets }] = bodies(send) as [Sent];
  expect(post.text).toBe("hello");
  expect(targets.map(({ connection }) => connection)).toEqual([
    alice.id,
    bob.id,
  ]);
  // It says what was done, and begins with an empty draft for one account.
  expect(document.querySelector("[role=status].notice")?.textContent).toMatch(
    /alice@.*Posted.*bob@.*Posted/,
  );
  expect(field("Text").value).toBe("");
  expect(find("Post as alice@misskey.example")).toHaveProperty(
    "disabled",
    true,
  );
  expect(accountStorage(alice).get("crosspost")).toBeNull();
});

test("only those that surely did not post are sent again", async () => {
  await write("hello");
  answers.set(
    send,
    results(
      result(alice, "posted"),
      result(bob, "refused", because("rate_limited")),
    ),
  );
  await click(both);
  const said = async () => {
    expect(row(alice.address).textContent).toContain("Posted");
    expect(row(bob.address).textContent).toContain("Not posted");
    await click(`Details of ${bob.address}`);
    expect(text()).toContain("Not posted. Because of rate_limited.");
  };
  await said();
  // Also after a reload, and without looking for it.
  await open(page);
  await said();
  expect(field("Text").value).toBe("hello");
  await type("Text", "again");
  answers.set(send, results(result(bob, "posted")));
  await click("Post as the account left");
  const [first, second] = bodies(send) as [Sent, Sent];
  expect(second.targets).toEqual([first.targets[1]]);
  expect(second.post.text).toBe("again");
  expect(field("Text").value).toBe("");
});

test("an unknown outcome takes the word of the author", async () => {
  await write("hello");
  answers.set(
    send,
    results(
      result(alice, "posted"),
      result(bob, "unknown", because("outcome_unknown")),
    ),
  );
  await click(both);
  expect(text()).toContain("It may have been posted or not.");
  expect(find("Nothing is left to send")).toHaveProperty("disabled", true);
  await click("It is not there: let me send it again");
  await click("Post as the account left");
  const [first, second] = bodies(send) as [Sent, Sent];
  expect(second.targets).toHaveLength(1);
  // The old key would give the old outcome.
  expect(second.targets[0]?.key).not.toBe(first.targets[1]?.key);
  await click("It is there");
  expect(field("Text").value).toBe("");
});

test("a lost answer is looked up, and nothing is sent by itself", async () => {
  await write("hello");
  answers.set(send, () => {
    throw new TypeError("offline");
  });
  await click(both);
  expect(text()).toContain("There was no answer when this was sent.");
  expect(find("Nothing is left to send")).toHaveProperty("disabled", true);
  answers.set(
    outcomes,
    results(result(alice, "posted"), result(bob, "not_sent")),
  );
  await open(page);
  expect(bodies(send)).toHaveLength(1);
  const [asking] = bodies(outcomes) as [Sent];
  expect(asking.targets.map(({ key }) => key)).toEqual(
    bodies(send)[0]?.targets.map(({ key }) => key),
  );
  expect(find("Post as the account left")).toHaveProperty("disabled", false);
});

test("a slow server is looked at again until it has answered", async () => {
  await write("hello");
  answers.set(send, results(result(alice, "posted"), result(bob, "sending")));
  await click(both);
  answers.set(outcomes, results(result(bob, "sending")));
  await wait(5_000);
  expect(row(bob.address).textContent).toContain("On its way");
  expect(field(bob.address)).toHaveProperty("disabled", true);
  await click(`Details of ${bob.address}`);
  expect(text()).toContain("has not answered yet");
  answers.set(outcomes, results(result(bob, "posted")));
  await wait(5_000);
  expect(field("Text").value).toBe("");
  expect(bodies(send)).toHaveLength(1);
});

test("nothing was done with the accounts of somebody else", async () => {
  await write("hello");
  answers.set(send, refusal("other_connection"));
  await click(both);
  expect(text()).toContain("Because of other_connection.");
  expect(field("Text").value).toBe("hello");
  expect(find(both)).toHaveProperty("disabled", false);
});

test("what does not fit shows before it is sent, and a text of its own", async () => {
  answers.set(
    check,
    results(
      result(alice, "not_sent"),
      result(bob, "refused", {
        ...because("invalid"),
        hints: ["No :cat:."],
        signs: ["1 emoji missing"],
      }),
    ),
  );
  await write("much too long");
  // This needs no answer, and nothing can be sent like this.
  expect(row(bob.address).textContent).toContain("3 too long");
  expect(find(both)).toHaveProperty("disabled", true);
  expect(text()).toContain("One account has a problem.");
  await wait(1_000);
  expect(row(bob.address).textContent).toContain(
    "3 too long +1, 1 emoji missing",
  );
  expect(text()).not.toContain("No :cat:.");
  await click(`Details of ${bob.address}`);
  expect(text()).toContain("has 13 characters, and this server takes 10.");
  expect(text()).toContain("No :cat:.");
  await click(`Another text for ${bob.address}`);
  expect(text()).toContain("13 of 10 characters, the same as above");
  await type("Text for this account", "short");
  // The answer is about the text before this, so one can try.
  expect(row(bob.address).textContent).toContain("Cannot post");
  expect(find(both)).toHaveProperty("disabled", false);
  answers.set(send, results(result(alice, "posted"), result(bob, "posted")));
  await click(both);
  expect(bodies(send)[0]?.targets.map((target) => target.text)).toEqual([
    null,
    "short",
  ]);
});

test("whoever closes the composer knows whether the choice is kept", async () => {
  const states: ComposerState[] = [];
  // The page would have noticed who is logged in.
  localStorage.setItem("mikao:reader", "carol");
  document.body.innerHTML = "<main></main>";
  const root = createRoot(document.body.firstElementChild as Element);
  await act(async () =>
    root.render(
      <AccountsContext value={{ current: alice, all: [alice, bob] }}>
        <Composer
          composer={page.data.composer}
          posted={() => {}}
          scheduled={() => {}}
          report={(state) => {
            states.push(state);
          }}
        />
      </AccountsContext>,
    ),
  );
  await type("Text", "hello");
  await openChoice();
  await act(async () => field(bob.address).click());
  expect(states.at(-1)).toMatchObject({ unsent: true, kept: true });
  // Nothing says what became of it, and the browser has no room for that.
  const full = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("full");
  });
  answers.set(
    send,
    results(result(alice, "posted"), result(bob, "unknown", because("x"))),
  );
  await click(both);
  full.mockRestore();
  expect(states.at(-1)).toMatchObject({
    busy: false,
    unsent: true,
    kept: false,
  });
  await act(async () => root.unmount());
});

/** Stands in for uploads, each of which gets an id of its own. */
class Upload {
  static urls: string[] = [];
  static expired = false;
  upload = {};
  status = 201;
  responseText = "";
  onload = () => {};
  open(_: string, url: string) {
    Upload.urls.push(url);
  }
  setRequestHeader() {}
  abort() {}
  send() {
    this.responseText = JSON.stringify({
      ...{ id: `f${Upload.urls.length}`, name: "a.png", type: "image/png" },
      ...{ size: 1, url: "", thumbnailUrl: "", width: 0, height: 0 },
      ...{ description: "", sensitive: false },
      ...(Upload.expired && { keptUntil: "2026-01-01T00:00:00Z" }),
    });
    this.onload();
  }
}
const attach = () =>
  act(async () => {
    const input = field("Attach files");
    const file = new File(["a"], "a.png", { type: "image/png" });
    Object.defineProperty(input, "files", {
      value: [file],
      configurable: true,
    });
    input.dispatchEvent(new Event("change", { bubbles: true }));
  });

test.each([
  ["a note that is marked", withPosts, everything],
  ["a file that is marked", everything, withPosts],
])("%s stays so on both kinds of servers", async (_, page0, other) => {
  vi.stubGlobal("XMLHttpRequest", Upload);
  Upload.urls = [];
  const account = { ...alice, can: page0 };
  bob.can = other;
  await open(page, reader("carol"), account);
  await type("Text", "x");
  await attach();
  if (page0.sensitiveNotes) {
    await act(async () => field("The files are sensitive").click());
  } else {
    await click("Edit a.png");
    await act(async () => field("Sensitive").click());
    await click("Done");
  }
  await openChoice();
  await act(async () => field(bob.address).click());
  const marked = { id: "f1", name: "a.png", description: "", sensitive: true };
  answers.set(
    `PUT /api/v1/accounts/${alice.address}/files/f1`,
    json({ ...marked }),
  );
  answers.set(
    `PUT /api/v1/accounts/${bob.address}/files/f2`,
    json({ ...marked, id: "f2" }),
  );
  answers.set(
    send,
    results(result(alice, "posted"), result(bob, "refused", because("x"))),
  );
  await click(both);
  // Only a server that marks files is told of each.
  const told = asked.filter(({ what }) => what.startsWith("PUT"));
  expect(told.map(({ what }) => what.split("/").at(-1))).toEqual([
    page0.sensitiveNotes ? "f2" : "f1",
  ]);
  const [sent] = asked
    .filter(({ what }) => what === send)
    .map(({ body }) => body as { targets: { files: object[] }[] });
  expect(sent?.targets.map(({ files }) => files)).toMatchObject([
    [{ id: "f1", sensitive: true }],
    [{ id: "f2", sensitive: true }],
  ]);
  // The other account has its copy already.
  await click("Post as the account left");
  expect(Upload.urls).toHaveLength(2);
  bob.can = everything;
});

test("a copy that the server has deleted since is uploaded again", async () => {
  vi.stubGlobal("XMLHttpRequest", Upload);
  Upload.urls = [];
  await write("x");
  await attach();
  Upload.expired = true;
  answers.set(
    send,
    results(result(alice, "posted"), result(bob, "refused", because("x"))),
  );
  await click(both);
  Upload.expired = false;
  await click("Post as the account left");
  expect(Upload.urls).toHaveLength(3);
});

const saved = (changes: Partial<AccountSet>): AccountSet => ({
  id: "s1",
  name: "News",
  accounts: [alice, bob].map(({ id, address, state }) => ({
    connection: id,
    account: address,
    state,
  })),
  missing: 0,
  ...changes,
});
const openChoice = () =>
  act(async () => {
    const details =
      document.querySelector<HTMLDetailsElement>(".crosspost-choice");
    if (details) details.open = true;
    details?.dispatchEvent(new Event("toggle"));
  });

test("a saved choice says what has changed, and can be replaced", async () => {
  answers.set(
    sets,
    json({
      items: [saved({ missing: 2, accounts: saved({}).accounts.slice(1) })],
    }),
  );
  await open(page);
  await openChoice();
  await type("Text", "x");
  await click("News (1)");
  expect(text()).toContain("2 accounts were removed since you saved");
  expect(text()).toContain(`does not have ${alice.address}`);
  expect(has(both)).toBe(true);
  // The field comes when somebody wants it, and the enter key posts nothing.
  expect(text()).not.toContain("Save this choice as");
  await click("Save this choice");
  await type("Save this choice as", "news");
  expect(has("Replace")).toBe(true);
  answers.set("PUT /api/v1/me/account-sets/s1", json(saved({})));
  await act(async () =>
    field("Save this choice as").dispatchEvent(
      new KeyboardEvent("keydown", {
        ...{ key: "Enter", bubbles: true, cancelable: true },
      }),
    ),
  );
  expect(bodies(send)).toEqual([]);
  expect(has("Save this choice")).toBe(true);
  expect(asked.find(({ what }) => what.startsWith("PUT"))?.body).toEqual({
    name: "news",
    connections: [alice.id, bob.id],
  });
  expect(text()).not.toContain("were removed");
});

test("an account that cannot post keeps the others from posting", async () => {
  bob.state = "invalid";
  answers.set(sets, json({ items: [saved({})] }));
  await open(page);
  await openChoice();
  await type("Text", "x");
  expect(field(bob.address)).toHaveProperty("disabled", true);
  await click("News (2)");
  expect(row(bob.address).textContent).toContain("Cannot post");
  await click(`Details of ${bob.address}`);
  expect(text()).toContain("It cannot post: It needs a new access token.");
  expect(find(both)).toHaveProperty("disabled", true);
  await act(async () => field(bob.address).click());
  expect(has("Post as alice@misskey.example")).toBe(true);
});

test("a closed list still says who posts, and that something is wrong", async () => {
  answers.set(
    check,
    results(
      result(alice, "not_sent", { hints: ["Look."], signs: ["markup shows"] }),
      result(bob, "not_sent"),
    ),
  );
  await write("hello");
  await wait(1_000);
  // The account of the page has no box to uncheck.
  expect(row(alice.address).textContent).toContain("markup shows");
  expect(row(alice.address).querySelector("input")).toBeNull();
  const details = document.querySelector<HTMLDetailsElement>(
    ".crosspost-choice",
  ) as HTMLDetailsElement;
  await act(async () => {
    details.open = false;
    details.dispatchEvent(new Event("toggle"));
  });
  expect(details.textContent).toContain(
    "1 chosen, 1 with something to look at",
  );
  expect(details.querySelector(".sign.warning")?.textContent).toBe("1");
  expect(rows()).toEqual([]);
  expect(find(both)).toHaveProperty("disabled", false);
});

test("an account that was removed since can only be left out", async () => {
  await write("hello");
  const stored = JSON.parse(accountStorage(alice).get("crosspost") ?? "");
  stored.targets[1].id = "gone";
  accountStorage(alice).set("crosspost", JSON.stringify(stored));
  await open(page);
  await openChoice();
  expect(row("An account that was removed").textContent).toContain("Removed");
  expect(find(both)).toHaveProperty("disabled", true);
  await act(async () => field("An account that was removed").click());
  expect(has("Post as alice@misskey.example")).toBe(true);
});

const together = (state: ScheduledPost["state"]): ScheduledPost => ({
  ...scheduledPost,
  state: "pending",
  together: [alice, bob].map(({ id, address }, i) => ({
    id: i === 0 ? scheduledPost.id : "other",
    connection: id,
    account: address,
    state: i === 0 ? "pending" : state,
    at: scheduledPost.at,
    version: 1,
    ownText: false,
    text: scheduledPost.post?.text ?? "",
    problem: "",
    noteId: "",
  })),
});

test("scheduled posts are cancelled together, and it says which are too late", async () => {
  await open({
    name: "scheduled",
    data: { posts: { waiting: [together("pending")], posted: [] } },
  });
  expect(has("Cancel only this one")).toBe(true);
  expect(has("Change only this one")).toBe(true);
  await click("Cancel all 2");
  answers.set(
    `${send}/scheduled/cancel`,
    results(
      result(alice, "scheduled"),
      result(bob, "refused", because("scheduled_sending")),
    ),
  );
  await act(async () => {
    const [, confirm] = [
      ...document.querySelectorAll<HTMLButtonElement>("button"),
    ].filter((button) => button.textContent === "Cancel all 2");
    confirm?.click();
  });
  expect(text()).toContain(`${bob.address}: Because of scheduled_sending.`);
});

test("changing all names each with its version", async () => {
  await open({
    name: "edit-scheduled",
    data: {
      post: together("failed"),
      composer: { textLimit: 3000, fileLimit: 1000, ...limits, target: null },
      gone: false,
      all: true,
    },
  });
  await type("Text", "changed");
  answers.set(
    "PUT /api/v1/me/crossposts/scheduled",
    results(
      result(alice, "not_sent"),
      result(bob, "refused", because("scheduled_posted")),
    ),
  );
  await click("Save as alice@misskey.example and the others");
  expect(asked.find(({ what }) => what.startsWith("PUT"))?.body).toMatchObject({
    post: { text: "changed", fileIds: [] },
    posts: [
      { connection: alice.id, version: 1, text: null },
      { connection: bob.id, id: "other", version: 1, text: null },
    ],
  });
  expect(text()).toContain("Nothing was changed.");
  expect(text()).toContain("Because of scheduled_posted.");
});
