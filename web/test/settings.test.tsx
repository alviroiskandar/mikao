// @vitest-environment jsdom
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { App } from "../src/App";
import type { View } from "../src/pagedata.gen";
import { noAccounts, pages, reader } from "./pages";

let root: Root;
const fetched = vi.fn<typeof fetch>();

/** The page with these values in place of those of the example. */
function viewWith(values: Record<string, string> = {}): View {
  const page = pages.find((page) => page.name === "system-settings");
  if (page?.name !== "system-settings") throw new Error("no example");
  const settings = page.data.settings.map((setting) => ({
    ...setting,
    value: values[setting.name] ?? setting.value,
  }));
  return {
    theme: "system",
    user: reader("root", "settings"),
    page: { ...page, data: { settings } },
    ...noAccounts,
  };
}

const done = () => new Response(null, { status: 204 });
const conflict = () =>
  Response.json(
    { error: { code: "setting_changed", message: "Changed." } },
    { status: 409 },
  );

/** What was sent to change a setting, leaving out requests for the page. */
const sent = () =>
  fetched.mock.calls
    .filter(([, init]) => init?.method === "PUT")
    .map(([url, init]) => [url, JSON.parse(String(init?.body))]);

const alerts = () =>
  [...document.querySelectorAll("[role=alert]")].map((e) => e.textContent);
const statuses = () =>
  [...document.querySelectorAll("[role=status]")].map((e) => e.textContent);

const checkbox = () =>
  document.querySelector("[type=checkbox]") as HTMLInputElement;
const textarea = () =>
  document.querySelector("textarea") as HTMLTextAreaElement;
const save = (input: HTMLElement) =>
  act(async () => input.closest("form")?.querySelector("button")?.click());

beforeEach(async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.stubGlobal("fetch", fetched);
  document.body.innerHTML = '<div id="root"></div>';
  root = createRoot(document.body.firstElementChild as Element);
  await act(async () => root.render(<App view={viewWith()} />));
});

afterEach(async () => {
  await act(async () => root.unmount());
  vi.resetAllMocks();
});

test("saving shows the value as mikao stores it", async () => {
  expect(textarea().value).toBe("https://a.example.com\nhttps://b.example.com");
  textarea().value = "C.example.com";
  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(
    Response.json(viewWith({ "allowed-servers": "https://c.example.com" })),
  );
  await save(textarea());
  expect(sent()).toEqual([
    [
      "/api/v1/admin/settings/allowed-servers",
      {
        value: "C.example.com",
        seen: "https://a.example.com https://b.example.com",
      },
    ],
  ]);
  expect(textarea().value).toBe("https://c.example.com");
  expect(alerts()).toEqual([]);
  expect(statuses()).toEqual(["", "Saved.", ""]);
});

test("an empty list means any server, a box without a tick off", async () => {
  textarea().value = " \n";
  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(
    Response.json(viewWith({ "allowed-servers": "any" })),
  );
  await save(textarea());
  expect(textarea().value).toBe("");

  checkbox().checked = false;
  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(
    Response.json(
      viewWith({ "allowed-servers": "any", "new-connections": "false" }),
    ),
  );
  await save(checkbox());
  expect(checkbox().checked).toBe(false);
  expect(sent().map(([, body]) => body.value)).toEqual(["any", "false"]);
});

test("a change by somebody else is shown before it is replaced", async () => {
  textarea().value = "https://mine.example.com";
  fetched.mockResolvedValueOnce(conflict());
  const theirs = "https://theirs.example.com";
  fetched.mockResolvedValueOnce(
    Response.json(viewWith({ "allowed-servers": theirs })),
  );
  await save(textarea());
  expect(alerts().join()).toContain("Changed.");
  expect(alerts().join()).toContain(theirs);
  // What was typed is not lost.
  expect(textarea().value).toBe("https://mine.example.com");

  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(
    Response.json(viewWith({ "allowed-servers": "https://mine.example.com" })),
  );
  await save(textarea());
  expect(sent()[1]?.[1]).toEqual({
    value: "https://mine.example.com",
    seen: theirs,
  });
  expect(alerts()).toEqual([]);
});

test("saving one setting reveals a change of another", async () => {
  textarea().value = "https://mine.example.com";
  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(
    Response.json(viewWith({ "allowed-servers": "any" })),
  );
  await save(checkbox());
  expect(alerts()).toEqual([expect.stringContaining("any server")]);
  expect(textarea().value).toBe("https://mine.example.com");
});

test("a number is sent as it was typed", async () => {
  const input = document.querySelector("[type=number]") as HTMLInputElement;
  expect(input.value).toBe("20");
  input.value = "5";
  fetched.mockResolvedValueOnce(done());
  fetched.mockResolvedValueOnce(
    Response.json(viewWith({ "connections-per-user": "5" })),
  );
  await save(input);
  expect(sent()).toEqual([
    ["/api/v1/admin/settings/connections-per-user", { value: "5", seen: "20" }],
  ]);
});
