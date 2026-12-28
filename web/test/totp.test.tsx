// @vitest-environment jsdom
import { decodeQR } from "qr/decode.js";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import type { Page, TOTP, View } from "../src/pagedata.gen";
import { noAccounts, reader } from "./pages";

let root: Root;
const leave = vi.fn();
const fetched = vi.fn<typeof fetch>();

const viewOf = (page: Page): View => ({
  theme: "system",
  user: page.name === "login" ? null : reader("alice"),
  page,
  ...noAccounts,
});
const login: Page = { name: "login", data: { next: "/there" } };
const settings = (totp: Partial<TOTP>): Page => ({
  name: "account-settings",
  data: {
    name: "alice",
    totp: { on: false, secretLost: false, recoveryCodes: 0, ...totp },
    sessions: [],
  },
});

beforeEach(() => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", fetched);
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.body.firstElementChild as Element);
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.resetAllMocks();
});

const show = (page: Page) =>
  act(async () => root.render(<App view={viewOf(page)} leave={leave} />));

const click = (text: string) =>
  act(async () => {
    const buttons = [...document.querySelectorAll("button")];
    const found = buttons.find((button) => button.textContent === text);
    if (!found) throw new Error(`no button says ${text}`);
    found.click();
  });

/** Types into the last field with this name. */
function fill(name: string, value: string) {
  const found = [
    ...document.querySelectorAll<HTMLInputElement>(`[name=${name}]`),
  ].at(-1);
  if (!found) throw new Error(`no field ${name}`);
  found.value = value;
}

const field = () => document.querySelector<HTMLInputElement>("[name=code]");
const text = () => document.querySelector("main")?.textContent;
const bodies = () =>
  fetched.mock.calls.map(([, init]) =>
    init?.body ? JSON.parse(String(init.body)) : null,
  );
const refusal = (code: string, message: string) =>
  Response.json({ error: { code, message } }, { status: 403 });
const done = () => new Response(null, { status: 204 });

test("the login asks for a code only once mikao does", async () => {
  await show(login);
  expect(field()).toBeNull();
  fill("name", "alice");
  fill("password", "secret");
  fetched.mockResolvedValueOnce(refusal("code_required", "A code."));
  await click("Log in");
  // It is the next step and no failure.
  expect(document.querySelector("[role=alert]")).toBeNull();
  expect(field()).toBe(document.activeElement);
  expect(field()?.autocomplete).toBe("one-time-code");
  expect(field()?.inputMode).toBe("numeric");

  fill("code", "123 456");
  fetched.mockResolvedValueOnce(refusal("wrong_code", "It is wrong."));
  await click("Log in");
  expect(document.querySelector("[role=alert]")?.textContent).toBe(
    "It is wrong.",
  );
  fetched.mockResolvedValueOnce(done());
  await click("Log in");
  expect(bodies()).toEqual([
    { name: "alice", password: "secret" },
    { name: "alice", password: "secret", code: "123 456" },
    { name: "alice", password: "secret", code: "123 456" },
  ]);
  expect(leave).toHaveBeenCalledExactlyOnceWith("/there");
});

test("another name is not asked for the code of the first", async () => {
  await show(login);
  fill("name", "alice");
  fill("password", "secret");
  fetched.mockResolvedValueOnce(refusal("code_required", "A code."));
  await click("Log in");
  const type = (name: string) =>
    act(async () => {
      const input = document.querySelector("[name=name]") as HTMLInputElement;
      // React notices only what goes past its own setter.
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value",
      )?.set?.call(input, name);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  await type("bob");
  expect(field()).toBeNull();
  fetched.mockResolvedValueOnce(done());
  await click("Log in");
  expect(bodies()[1]).toEqual({ name: "bob", password: "secret" });
});

test("a recovery code has a field that takes letters", async () => {
  await show(login);
  fill("name", "alice");
  fill("password", "secret");
  fetched.mockResolvedValueOnce(refusal("code_required", "A code."));
  await click("Log in");
  await click("Use a recovery code");
  expect(field()).toBe(document.activeElement);
  expect(field()?.inputMode).toBe("");
  expect(field()?.autocomplete).toBe("off");
  await click("Use a code from the app");
  expect(field()).toBe(document.activeElement);
  expect(field()?.inputMode).toBe("numeric");
});

test.each([
  [4, false],
  [3, true],
  [0, true],
])("after a login that leaves %i recovery codes", async (left, told) => {
  await show(login);
  fill("name", "alice");
  fill("password", "secret");
  fetched.mockResolvedValueOnce(Response.json({ recoveryCodesLeft: left }));
  await click("Log in");
  if (told) {
    expect(text()).toContain(`You have ${left || "no"} recovery codes left`);
    expect(leave).not.toHaveBeenCalled();
    await click("Continue");
  }
  expect(leave).toHaveBeenCalledExactlyOnceWith("/there");
});

/** Paints the drawing of a QR code, and reads that. */
function scan(svg: SVGElement): string {
  const size = Number(svg.getAttribute("viewBox")?.split(" ")[2]);
  const scale = 4;
  const width = size * scale;
  const data = new Uint8ClampedArray(width * width * 4).fill(255);
  const path = svg.querySelector("path")?.getAttribute("d") ?? "";
  for (const [, x, y, length] of path.matchAll(/M(\d+) (\d+)h(\d+)v1h-\3z/g)) {
    for (let row = Number(y) * scale; row < (Number(y) + 1) * scale; row++) {
      const start = (row * width + Number(x) * scale) * 4;
      for (let i = 0; i < Number(length) * scale; i++) {
        data.fill(0, start + i * 4, start + i * 4 + 3);
      }
    }
  }
  return decodeQR({ width, height: width, data });
}

test("setting it up and turning it on", async () => {
  await show(settings({}));
  fill("current", "secret");
  const made = {
    secret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
    uri: "otpauth://totp/mikao.example:alice?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=mikao.example",
  };
  fetched.mockResolvedValueOnce(Response.json(made));
  await click("Continue");
  const svg = document.querySelector<SVGElement>("svg.qr");
  expect(svg && scan(svg)).toBe(made.uri);
  expect(text()).toContain("GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ");

  fill("code", "123456");
  const codes = ["AAAA-BBBB", "CCCC-DDDD"];
  fetched.mockResolvedValueOnce(Response.json({ recoveryCodes: codes }));
  fetched.mockResolvedValueOnce(
    Response.json(viewOf(settings({ on: true, recoveryCodes: 10 }))),
  );
  await click("Turn on");
  expect(bodies().slice(0, 2)).toEqual([
    { current: "secret" },
    { current: "secret", secret: made.secret, code: "123456" },
  ]);
  expect(text()).not.toContain("GEZD");
  expect(document.querySelector(".secret")?.textContent).toBe(codes.join("\n"));
  expect(text()).toContain("You have 10 recovery codes left");

  // Nothing of it is left for the way back.
  await act(async () => dispatchEvent(new Event("pagehide")));
  expect(document.querySelector(".secret")).toBeNull();
});

test("the setup can be given up", async () => {
  await show(settings({}));
  fill("current", "secret");
  fetched.mockResolvedValueOnce(Response.json({ secret: "ABCD", uri: "x" }));
  await click("Continue");
  await click("Cancel");
  expect(text()).not.toContain("ABCD");
  expect(text()).toContain("Set it up");
});

test("the settings warn of few recovery codes and a lost secret", async () => {
  await show(settings({ on: true, recoveryCodes: 4 }));
  expect(document.querySelector(".problem")).toBeNull();
  await act(async () => root.unmount());
  root = createRoot(document.getElementById("root") as Element);
  await show(settings({ on: true, recoveryCodes: 1 }));
  expect(text()).toContain("You have 1 recovery code left");
  expect(document.querySelector(".problem")?.textContent).toContain("few");
  await act(async () => root.unmount());
  root = createRoot(document.getElementById("root") as Element);
  await show(settings({ on: true, secretLost: true, recoveryCodes: 9 }));
  expect(document.querySelector(".problem")?.textContent).toContain("lost");
});
