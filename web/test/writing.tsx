import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { vi } from "vitest";

import { App } from "../src/App";
import type { Page, View } from "../src/pagedata.gen";
import { checkConnection } from "./connection";
import { accounts, reader } from "./pages";

export const alice = accounts[0] as View["accounts"][0];
export const api = "/api/v1/accounts/alice@misskey.example";

type Answer = () => Response | Promise<Response>;

/** What mikao answers, by method and path. */
export const answers = new Map<string, Answer>();
export const asked: { what: string; body: unknown }[] = [];
export const leave = vi.fn();

export const json =
  (body: unknown, status = 200): Answer =>
  () =>
    Response.json(body, { status });
export const refusal = (code: string, status = 409) =>
  json({ error: { code, message: `Because of ${code}.` } }, status);

let root: Root | null = null;

export function setUp() {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", async (url: string, init: RequestInit = {}) => {
    checkConnection(url, init);
    const what = `${init.method ?? "GET"} ${url}`;
    asked.push({ what, body: init.body && JSON.parse(String(init.body)) });
    const answer = answers.get(what);
    if (answer === undefined) throw new Error(`unexpected: ${what}`);
    return answer();
  });
  vi.stubGlobal("scrollTo", vi.fn());
  vi.stubGlobal(
    "confirm",
    vi.fn(() => true),
  );
  history.replaceState(null, "", "/a/alice@misskey.example/compose");
  answers.clear();
  asked.length = 0;
  leave.mockClear();
  localStorage.clear();
}

export async function tearDown() {
  await act(async () => root?.unmount());
  root = null;
}

export async function open(
  page: Page,
  user: View["user"] = reader("carol"),
  account = alice,
) {
  await tearDown();
  document.body.innerHTML = "<div></div>";
  root = createRoot(document.body.firstElementChild as Element);
  const view: View = {
    theme: "system",
    user,
    page,
    account: user && account,
    accounts: user ? accounts : [],
  };
  await act(async () => root?.render(<App view={view} leave={leave} />));
}

const named = (element: Element) =>
  element.getAttribute("aria-label") ?? element.textContent;

export function find(name: string, within: ParentNode = document) {
  const found = [
    ...within.querySelectorAll<HTMLElement>("button, a, summary"),
  ].find((element) => named(element) === name);
  if (found === undefined) throw new Error(`no "${name}"`);
  return found;
}
export const has = (name: string) =>
  [...document.querySelectorAll("button, a, summary")].some(
    (element) => named(element) === name,
  );

export const click = (name: string) => act(async () => find(name).click());

/** Finds an input by the text of its label. */
export function field(label: string) {
  const found = [...document.querySelectorAll("label")].find(
    ({ control, textContent }) =>
      (control?.getAttribute("aria-label") ?? textContent)?.startsWith(label),
  )?.control;
  if (!found) throw new Error(`no field "${label}"`);
  return found as HTMLInputElement;
}

export const type = (label: string, value: string) =>
  act(async () => {
    const input = field(label);
    const { prototype } = input.constructor as typeof HTMLInputElement;
    Object.getOwnPropertyDescriptor(prototype, "value")?.set?.call(
      input,
      value,
    );
    input.dispatchEvent(
      new Event(input.tagName === "SELECT" ? "change" : "input", {
        bubbles: true,
      }),
    );
  });

/** Says what is on an attached file, in its dialog. */
export async function describeFile(name: string, description: string) {
  await click(`Edit ${name}`);
  await type(/\.png$/.test(name) ? "Alt text" : "Description", description);
  await click("Done");
}

export const text = () => document.querySelector("main")?.textContent ?? "";
