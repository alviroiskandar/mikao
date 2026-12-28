// @vitest-environment jsdom
import { act } from "react";
import { hydrateRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";

import { App } from "../src/App";
import { render } from "../src/renderer/render";
import { accounts, noAccounts, pages, reader } from "./pages";

// React's development build, used here, reports every difference between
// the two renderings; the production build in a browser only some.
const views = pages.flatMap((page) =>
  [null, reader("alice"), reader("root", "users", "audit")].map((user) => ({
    page,
    user,
  })),
);

/** jsdom has none, as nothing is on a screen there. */
class NothingSeen {
  observe() {}
  disconnect() {}
}

test.each(views)(
  "$page.name for $user.name is the same on the server and in the browser",
  async ({ page, user }) => {
    vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
    vi.stubGlobal("IntersectionObserver", NothingSeen);
    const consoleError = vi.spyOn(console, "error");
    const recovered = vi.fn();
    const view = {
      theme: "dark",
      user,
      page,
      ...(user ? { account: accounts[0] ?? null, accounts } : noAccounts),
    } as const;

    const { html, head } = render(view);
    // The content security policy blocks style attributes in documents.
    expect(html).not.toContain("style=");
    document.body.innerHTML = `<div id="root">${html}</div>`;
    const root = document.body.firstElementChild as Element;
    await act(async () => {
      hydrateRoot(root, <App view={view} />, { onRecoverableError: recovered });
    });

    expect(consoleError).not.toHaveBeenCalled();
    expect(recovered).not.toHaveBeenCalled();
    expect(document.title).toBe(head.title);
    expect(root.querySelector("h1")).not.toBeNull();
  },
);
