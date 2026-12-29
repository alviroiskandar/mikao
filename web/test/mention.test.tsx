// @vitest-environment jsdom
import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { AccountsContext } from "../src/accounts";
import { AccountPath } from "../src/notes/account";
import { Content } from "../src/notes/Content";
import { maxPills } from "../src/notes/Mention";
import { Mfm } from "../src/notes/Mfm";
import type { Account, ContentNode } from "../src/pagedata.gen";
import { accounts, withPosts } from "./pages";

const alice = accounts[0] as Account;
const onMastodon = { ...alice, id: "m1", can: withPosts };

const as = (account: Account, children: ReactNode) => (
  <AccountsContext value={{ current: account, all: [account] }}>
    <AccountPath value="/a/alice@misskey.example">{children}</AccountPath>
  </AccountsContext>
);
const mfm = (text: string, host = "") => {
  const box = document.createElement("div");
  box.innerHTML = renderToStaticMarkup(
    as(alice, <Mfm text={text} emojis={{}} host={host} />),
  );
  return box;
};
const photos = (box: ParentNode) =>
  [...box.querySelectorAll<HTMLElement>(".mention-photo")].map((photo) =>
    photo.getAttribute("src"),
  );

let root: Root;
const box = () => document.body.firstElementChild as HTMLElement;
beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.useFakeTimers();
  document.body.innerHTML = "<div></div>";
  root = createRoot(box());
});
afterEach(async () => {
  await act(async () => root.unmount());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("photos have the address of the account's server", () => {
  const server = "https://misskey.example/avatar";
  expect(photos(mfm("@bob and @eve@far.example"))).toEqual([
    `${server}/@bob@misskey.example`,
    `${server}/@eve@far.example`,
  ]);
  // Without a host, it is somebody on the author's server.
  const remote = mfm("@bob @alice", "far.example");
  expect(photos(remote)).toEqual([
    `${server}/@bob@far.example`,
    `${server}/@alice@far.example`,
  ]);
  expect(remote.querySelector(".self")).toBeNull();
  // What one copies is the text.
  expect(remote.textContent).toBe("@bob@far.example @alice@far.example");
});

test("oneself looks different, however it is written", () => {
  for (const text of ["@Alice", "@alice@misskey.example"]) {
    const link = mfm(text).querySelector(".mention");
    expect(link?.classList).toContain("self");
    expect(link?.textContent?.toLowerCase()).toBe("@alice");
  }
  expect(mfm("@bob").querySelector(".self")).toBeNull();
});

test("links and what moves have no photos, nor have too many", () => {
  expect(photos(mfm("[@bob](https://a.example)"))).toEqual([]);
  const moved = mfm("$[position.x=2 @bob]");
  expect(photos(moved)).toEqual([]);
  expect(moved.querySelector("a")?.textContent).toBe("@bob");
  const many = mfm(Array.from({ length: 200 }, (_, i) => `@u${i}`).join(" "));
  expect(photos(many)).toHaveLength(maxPills);
  expect(many.querySelectorAll("a")).toHaveLength(200);
});

const mention = (id: string): ContentNode => ({
  kind: "mention",
  id,
  username: `u${id}`,
  host: "",
});

test("photos that the server does not name are asked for together", async () => {
  const asked: string[] = [];
  vi.stubGlobal("fetch", async (url: string) => {
    asked.push(url);
    return Response.json({ items: { p1: "https://media.example/1.png" } });
  });
  const show = (...ids: string[]) =>
    act(async () => {
      root.render(
        as(onMastodon, <Content nodes={ids.map(mention)} emojis={{}} />),
      );
    });
  await show("p1", "p2", "p1");
  // They show without, in the same room.
  expect(photos(box())).toEqual([null, null, null]);
  await act(() => vi.advanceTimersByTimeAsync(100));
  expect(asked).toEqual([
    "/api/v1/accounts/alice@misskey.example/photos?ids=p1,p2",
  ]);
  const one = "https://media.example/1.png";
  expect(photos(box())).toEqual([one, null, one]);

  // Nobody is asked twice, also if there is none.
  await show("p2");
  await act(() => vi.advanceTimersByTimeAsync(100));
  expect(asked).toHaveLength(1);

  await show(...Array.from({ length: 41 }, (_, i) => `q${i}`));
  await act(() => vi.advanceTimersByTimeAsync(200));
  expect(asked).toHaveLength(3);
});

test("a photo that does not load, and a server that does not answer", async () => {
  vi.stubGlobal("fetch", async () => {
    throw new TypeError("down");
  });
  await act(async () =>
    root.render(as(onMastodon, <Content nodes={[mention("x")]} emojis={{}} />)),
  );
  await act(() => vi.advanceTimersByTimeAsync(100));
  expect(box().textContent).toBe("@ux");
  await act(async () =>
    root.render(as(alice, <Mfm text="@bob" emojis={{}} host="" />)),
  );
  const image = box().querySelector("img");
  await act(async () => image?.dispatchEvent(new Event("error")));
  expect(photos(box())).toEqual([null]);
});
