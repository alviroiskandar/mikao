// @vitest-environment jsdom

import { renderToString } from "react-dom/server";
import { afterEach, expect, test, vi } from "vitest";
import { Avatar } from "../src/Avatar";
import { accountStorage } from "../src/accounts";
import type { Page, View } from "../src/pagedata.gen";
import { render } from "../src/renderer/render";
import { accounts, reader } from "./pages";

const [alice, bob] = accounts as [View["accounts"][0], View["accounts"][0]];

afterEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
});

test("what the browser keeps for an account stays with it", () => {
  // Another user of mikao may connect the same one.
  const other = { ...alice, id: "3" };
  expect(accountStorage(alice).set("draft", "from alice")).toBe(true);
  accountStorage(bob).set("draft", "from bob");
  expect(accountStorage(alice).get("draft")).toBe("from alice");
  expect(accountStorage(other).get("draft")).toBeNull();
  accountStorage(alice).remove("draft");
  expect(accountStorage(alice).get("draft")).toBeNull();
  expect(accountStorage(bob).get("draft")).toBe("from bob");
});

test("a browser that keeps nothing", () => {
  const refuse = () => {
    throw new DOMException("no", "SecurityError");
  };
  for (const name of ["getItem", "setItem", "removeItem"] as const) {
    vi.spyOn(Storage.prototype, name).mockImplementation(refuse);
  }
  const storage = accountStorage(alice);
  expect(storage.set("draft", "x")).toBe(false);
  expect(storage.get("draft")).toBeNull();
  storage.remove("draft");
});

test("a picture loads without a referrer, and only over https", () => {
  const html = renderToString(<Avatar url="https://media.example/a.png" />);
  expect(html).toContain('referrerPolicy="no-referrer"');
  for (const url of ["", "http://media.example/a.png", "javascript:alert(1)"]) {
    expect(renderToString(<Avatar url={url} />)).not.toContain("<img");
  }
});

test("a name of an account is text, beside its address", () => {
  const page = { name: "start", data: { open: true } } as Page;
  const { html } = render({
    theme: "system",
    user: reader("alice"),
    page,
    account: null,
    accounts,
  });
  expect(html).toContain("Alice &lt;b&gt;");
  expect(html).toContain("alice@misskey.example");
});
