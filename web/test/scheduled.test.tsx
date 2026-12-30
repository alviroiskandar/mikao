// @vitest-environment jsdom
import { act } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { accountStorage } from "../src/accounts";
import type { Page, ScheduledPost } from "../src/pagedata.gen";
import { chosen, offsetOf, scheduleOf, timesOf } from "../src/scheduled/time";
import { accounts, limits, reader, scheduledWith } from "./pages";
import {
  alice,
  answers,
  api,
  asked,
  click,
  field,
  has,
  json,
  open,
  refusal,
  setUp,
  tearDown,
  text,
  type,
} from "./writing";

beforeEach(() => {
  setUp();
  vi.stubEnv("TZ", "Europe/Berlin");
});
afterEach(async () => {
  await tearDown();
  vi.unstubAllEnvs();
  vi.useRealTimers();
});

const iso = (times: Date[]) => times.map((at) => at.toISOString().slice(0, 16));

test("times when clocks are changed", () => {
  expect(iso(timesOf("2027-01-15T18:00"))).toEqual(["2027-01-15T17:00"]);
  expect(iso(timesOf("2027-07-15T18:00"))).toEqual(["2027-07-15T16:00"]);
  // From 02:00 to 03:00 on 2027-03-28.
  expect(iso(timesOf("2027-03-28T01:59"))).toEqual(["2027-03-28T00:59"]);
  expect(iso(timesOf("2027-03-28T02:00"))).toEqual([]);
  expect(iso(timesOf("2027-03-28T02:59"))).toEqual([]);
  expect(iso(timesOf("2027-03-28T03:00"))).toEqual(["2027-03-28T01:00"]);
  // From 03:00 to 02:00 on 2027-10-31.
  const twice = ["2027-10-31T00:30", "2027-10-31T01:30"];
  expect(iso(timesOf("2027-10-31T02:30"))).toEqual(twice);
  expect(iso(timesOf("2027-10-31T03:00"))).toEqual(["2027-10-31T02:00"]);
  expect(timesOf("2027-02-30T03:00").length).toBeLessThan(2);
  expect(timesOf("")).toEqual([]);
  for (const at of twice.map((time) => new Date(`${time}Z`))) {
    expect(chosen(scheduleOf(at)).at).toEqual(at);
  }
  vi.stubEnv("TZ", "Asia/Kathmandu");
  expect(offsetOf(new Date("2027-01-15T00:00Z"))).toBe("UTC+05:45");
  vi.stubEnv("TZ", "America/New_York");
  expect(offsetOf(new Date("2027-01-15T00:00Z"))).toBe("UTC-05:00");
  expect(iso(timesOf("2027-11-07T01:30"))).toEqual([
    "2027-11-07T05:30",
    "2027-11-07T06:30",
  ]);
});

const compose: Page = {
  name: "compose",
  data: {
    composer: { textLimit: 0, fileLimit: 1000, ...limits, target: null },
  },
};
const button = "Schedule as alice@misskey.example";
const sent = (what: string) =>
  asked.filter((one) => one.what === what).map(({ body }) => body);
const draft = (name = "draft") => accountStorage(alice).get(name);

async function writeForLater() {
  vi.useFakeTimers({ now: new Date("2027-10-30T10:00Z"), toFake: ["Date"] });
  await open(compose);
  await type("Text", "later");
  await act(async () => field("Post it later").click());
}

test("a note is scheduled for the time that the clocks show here", async () => {
  await writeForLater();
  expect(field("Time").value).toBe("2027-10-30T13:00");
  expect(text()).toContain("In your time zone, Europe/Berlin, UTC+02:00.");
  await type("Time", "2027-10-31T02:30");
  await click(button); // Which one?
  expect(sent(`POST ${api}/scheduled`)).toEqual([]);
  expect(text()).toContain("comes twice");
  await act(async () => field("The second, UTC+01:00").click());
  answers.set(`POST ${api}/scheduled`, json(scheduledWith(), 201));
  await click(button);
  expect(sent(`POST ${api}/scheduled`)).toEqual([
    {
      key: expect.stringMatching(/^[0-9a-f-]{36}$/),
      at: "2027-10-31T01:30:00.000Z",
      post: expect.objectContaining({ text: "later" }),
      files: [],
      recipients: [],
    },
  ]);
  expect(text()).toContain("Scheduled as alice@misskey.example for");
  expect(field("Text").value).toBe("");
  expect(draft()).toBeNull();
});

test("nothing is sent for a time that is over or does not exist", async () => {
  await writeForLater();
  for (const [time, says] of [
    ["2027-10-30T11:00", "This time is over."],
    ["2028-03-26T02:30", "This time does not exist"],
    ["", "Choose a date and a time."],
  ] as const) {
    await type("Time", time);
    await act(async () => {
      document
        .querySelector("form")
        ?.dispatchEvent(
          new Event("submit", { bubbles: true, cancelable: true }),
        );
    });
    expect(text()).toContain(says);
  }
  expect(asked).toEqual([]);
});

test("a lost answer does not lead to a second post", async () => {
  await writeForLater();
  answers.set(`POST ${api}/scheduled`, () => {
    throw new TypeError("failed");
  });
  await click(button);
  await open(compose);
  expect(text()).toContain("mikao posts this draft only once");
  // It has another time now, so mikao says what it knows.
  await type("Time", "2027-11-01T10:00");
  answers.set(`POST ${api}/scheduled`, refusal("already_scheduled"));
  await click(button);
  const [first, second] = sent(`POST ${api}/scheduled`) as { key: string }[];
  expect(second?.key).toBe(first?.key);
  expect(text()).toContain("You can change it among the scheduled posts");
  await open(compose);
  expect(has(button)).toBe(false);
  await click("Discard this draft");
  expect(field("Text").value).toBe("");
});

const edit = (post: ScheduledPost): Page => ({
  name: "edit-scheduled",
  data: {
    post,
    composer: { textLimit: 0, fileLimit: 1000, ...limits, target: null },
    gone: false,
    all: false,
  },
});
const save = "Save as alice@misskey.example";

test("a scheduled post is changed in the composer", async () => {
  vi.useFakeTimers({ now: new Date("2026-12-28T10:00Z"), toFake: ["Date"] });
  const file = { id: "f1", name: "a.png", description: "A", sensitive: true };
  const vic = { id: "u9", username: "vic", host: "b.example" };
  const post = scheduledWith({ files: [file], recipients: [vic], version: 7 });
  if (post.post) {
    post.post.visibility = "specified";
    post.post.recipientIds = ["u9"];
    post.post.fileIds = ["f1"];
  }
  await open(compose);
  await type("Text", "another draft");
  await open(edit(post));
  expect(field("Text").value).toBe("Happy\nnew <b>year</b>");
  expect(field("Time").value).toBe("2026-12-31T12:00");
  expect(text()).toContain("@vic@b.example");
  await click("Edit a.png");
  expect(field("Alt text").value).toBe("A");
  await click("Done");
  const leaving = () =>
    !dispatchEvent(new Event("beforeunload", { cancelable: true }));
  expect(leaving()).toBe(false);
  await type("Text", "changed");
  expect(leaving()).toBe(true);
  // It is a draft of its own, and only for this version.
  await open(edit({ ...post, version: 8 }));
  expect(field("Text").value).toBe("Happy\nnew <b>year</b>");
  await type("Text", "changed");
  await open(edit({ ...post, version: 8 }));
  expect(field("Text").value).toBe("changed");
  expect(draft()).toContain("another draft");

  answers.set(`PUT ${api}/scheduled/s1`, refusal("scheduled_sending"));
  await click(save);
  expect(text()).toContain("Because of scheduled_sending.");
  answers.set(`PUT ${api}/scheduled/s1`, json(scheduledWith({ version: 9 })));
  const view = {
    theme: "system",
    user: reader("carol"),
    page: { name: "scheduled", data: { posts: { waiting: [], posted: [] } } },
    account: alice,
    accounts,
  };
  answers.set(
    "GET /api/v1/pages/a/alice@misskey.example/scheduled",
    json(view),
  );
  await click(save);
  expect(sent(`PUT ${api}/scheduled/s1`)[1]).toEqual({
    version: 8,
    at: "2026-12-31T11:00:00.000Z",
    post: { ...post.post, text: "changed" },
    files: [file],
    recipients: [vic],
  });
  expect(draft("draft:scheduled:s1")).toBeNull();
  await vi.waitFor(() => expect(text()).toContain("None."));
});

test("an unknown post waits for the reader", async () => {
  const post = scheduledWith({ state: "unknown", version: 3 });
  const page: Page = {
    name: "scheduled",
    data: { posts: { waiting: [post], posted: [] } },
  };
  history.replaceState(null, "", "/a/alice@misskey.example/scheduled");
  await open(page);
  expect(text()).toContain("It may have been posted or not.");
  expect(has("Change")).toBe(false);
  const resolve = `POST ${api}/scheduled/s1/resolve`;
  // Another tab was faster.
  answers.set(resolve, refusal("scheduled_changed"));
  const shown = "GET /api/v1/pages/a/alice@misskey.example/scheduled";
  answers.set(
    shown,
    json({
      theme: "system",
      user: reader("carol"),
      page,
      account: alice,
      accounts,
    }),
  );
  await click("It was posted");
  expect(sent(resolve)).toEqual([{ version: 3, posted: true }]);
  expect(text()).toContain("Because of scheduled_changed.");
  expect(sent(shown)).toHaveLength(1);
  answers.set(resolve, json(scheduledWith()));
  await click(
    Date.now() < Date.parse(post.at)
      ? "It was not posted: send it at its time"
      : "It was not posted: send it now",
  );
  expect(sent(resolve)[1]).toEqual({ version: 3, posted: false });
  expect(text()).not.toContain("Because of");
});

test("a post for others than chosen shows until its author knows", async () => {
  const message = "The note does not stay on its server.";
  const post = scheduledWith({
    state: "posted",
    version: 4,
    post: null,
    noteId: "n1",
    problem: { code: "other_audience", message },
  });
  history.replaceState(null, "", "/a/alice@misskey.example/scheduled");
  await open({
    name: "scheduled",
    data: { posts: { waiting: [], posted: [post] } },
  });
  expect(text()).toContain(message);
  const resolve = `POST ${api}/scheduled/s1/resolve`;
  answers.set(resolve, json(scheduledWith({ state: "posted", post: null })));
  answers.set(
    "GET /api/v1/pages/a/alice@misskey.example/scheduled",
    refusal("not_found", 404),
  );
  await click("I know about this");
  expect(sent(resolve)).toEqual([{ version: 4, posted: true }]);
});

test("the page looks again when a post is due", async () => {
  vi.useFakeTimers({
    now: new Date("2026-12-31T10:59Z"),
    toFake: [
      "Date",
      "setTimeout",
      "clearTimeout",
      "setInterval",
      "clearInterval",
    ],
  });
  const page = (...waiting: ScheduledPost[]): Page => ({
    name: "scheduled",
    data: { posts: { waiting, posted: [] } },
  });
  await open(page(scheduledWith()));
  const shown = `GET /api/v1/pages${location.pathname}`;
  const rest = { theme: "system", user: reader("carol"), account: alice };
  answers.set(shown, json({ ...rest, page: page(), accounts }));
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
  const back = () =>
    act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
  await act(async () => vi.advanceTimersByTime(90_000));
  expect(sent(shown)).toHaveLength(0);
  hidden.mockReturnValue(false);
  await back();
  expect(sent(shown)).toHaveLength(1);
  expect(text()).toContain("None.");
  await back();
  expect(sent(shown)).toHaveLength(1);
  hidden.mockRestore();
});

test("the page looks again calmly, however close the time is", async () => {
  // 7 seconds after the time of the post, but for some milliseconds.
  vi.useFakeTimers({
    now: new Date("2026-12-31T11:00:06.995Z"),
    toFake: [
      "Date",
      "setTimeout",
      "clearTimeout",
      "setInterval",
      "clearInterval",
    ],
  });
  await open({
    name: "scheduled",
    data: { posts: { waiting: [scheduledWith()], posted: [] } },
  });
  const shown = `GET /api/v1/pages${location.pathname}`;
  answers.set(shown, () => new Promise<Response>(() => {}));
  await act(async () => vi.advanceTimersByTime(4));
  expect(sent(shown)).toHaveLength(0);
  await act(async () => vi.advanceTimersByTime(10_000));
  expect(sent(shown)).toHaveLength(1);
  await act(async () => vi.advanceTimersByTime(10_000));
  expect(sent(shown)).toHaveLength(2);
});

test("what was not posted as planned shows on every page", async () => {
  await open(compose);
  // Of the other account.
  const link = "2 scheduled posts of bob@localhost:3000 were not posted";
  const found = [...document.querySelectorAll("a")].find((element) =>
    element.getAttribute("aria-label")?.startsWith(link),
  );
  expect(found?.getAttribute("href")).toBe("/a/bob@localhost:3000/scheduled");
});
