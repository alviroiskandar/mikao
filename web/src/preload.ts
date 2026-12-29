import { useEffect, useRef } from "react";

import { accountPath } from "./accounts";
import type { PageCache } from "./cache";
import { pathOf } from "./Link";
import { failureOf, fetchView } from "./navigation";
import { userPath } from "./notes/account";
import type { Account, View } from "./pagedata.gen";

export const preloading = {
  /** How long the page that shows has the network to itself. */
  pause: 500,
  /** How many are loaded at once. The reader's own clicks need room, too. */
  atOnce: 2,
  /** Of how many other accounts the first page is loaded. */
  others: 3,
};

const isUsed = ({ state }: Account) => state === "active";

/** The pages that the reader most likely goes to next, the likeliest first. */
export function nextPages(
  current: Account,
  all: Account[],
): { account: Account; path: string }[] {
  const pages: { account: Account; path: string }[] = [];
  const add = (account: Account, href: string) =>
    pages.push({ account, path: pathOf(new URL(href, location.href)) });
  if (isUsed(current)) {
    const base = accountPath(current);
    const { can, lacks } = current;
    const [first, ...others] = can.timelines;
    if (first) add(current, `${base}/${first}`);
    if (can.notifications && !lacks.includes("read:notifications")) {
      add(current, `${base}/notifications`);
    }
    for (const name of others) add(current, `${base}/${name}`);
    const username = current.address.slice(0, current.address.lastIndexOf("@"));
    add(current, userPath(base, username, ""));
  }
  const others = all.filter((one) => isUsed(one) && one.id !== current.id);
  for (const one of others.slice(0, preloading.others)) {
    add(one, `${accountPath(one)}/home`);
  }
  return pages;
}

/** Whether the browser was told to save data. Not all of them say. */
const savesData = () =>
  (navigator as { connection?: { saveData?: boolean } }).connection
    ?.saveData === true;

/** Ends when somebody looks at the document. */
const seen = (signal: AbortSignal) =>
  new Promise<void>((done) => {
    const look = () => document.visibilityState === "visible" && done();
    document.addEventListener("visibilitychange", look, { signal });
    look();
  });

/**
 * Loads pages into the cache that the reader has not been to, once for each
 * account that they turn to. A failure is no concern of theirs: the page is
 * loaded when they go there.
 */
export function usePreload(view: View, cache: PageCache, isOn: boolean) {
  const now = useRef(view);
  now.current = view;
  const id = view.account?.id;
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for an account
  useEffect(() => {
    // Not from the settings, where accounts are removed, nor from the columns of
    // advanced mode, which load what they show by themselves.
    if (!isOn || view.account === null || savesData()) return;
    const controller = new AbortController();
    const { signal } = controller;
    const waiting = nextPages(view.account, view.accounts);

    async function load(account: Account, path: string) {
      const { moment } = cache;
      const at = Date.now();
      const found = await fetchView(path, signal);
      if (
        signal.aborted ||
        failureOf(found) !== "" ||
        found.account?.id !== account.id ||
        found.user?.name !== now.current.user?.name
      ) {
        return;
      }
      cache.add(account, path, { page: found.page, moment, at });
    }
    async function work() {
      for (;;) {
        await seen(signal);
        const next = waiting.shift();
        if (signal.aborted || next === undefined) return;
        const { account, path } = next;
        if (path === pathOf(location) || cache.has(account, path)) continue;
        await cache.expect(account, path, load(account, path));
      }
    }
    const timer = setTimeout(() => {
      for (let i = 0; i < preloading.atOnce; i++) void work();
    }, preloading.pause);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [id, isOn, cache]);
}
