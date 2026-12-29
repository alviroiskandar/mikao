import { useCallback, useSyncExternalStore } from "react";

import { useAccounts } from "../accounts";
import { sendAs } from "../api";
import type { Account, UserPhotos } from "../pagedata.gen";

/** How many mikao finds at once. */
const atOnce = 40;
/** Of an account, as long as the document lives. */
const maxKept = 2_000;
/** In milliseconds, so that all of a page are asked for together. */
const pause = 50;

/**
 * The photos of users of one account's server, by their ids. They are asked
 * for only once something shows without them, and nothing waits for them.
 */
class Photos {
  /** Those without a photo have an empty one. */
  private known = new Map<string, string>();
  private wanted = new Set<string>();
  private listeners = new Set<() => void>();
  private timer: ReturnType<typeof setTimeout> | undefined;

  constructor(private account: Account) {}

  listen(id: string, listener: () => void) {
    this.listeners.add(listener);
    if (!this.known.has(id)) {
      this.wanted.add(id);
      this.timer ??= setTimeout(() => void this.ask(), pause);
    }
    return () => {
      this.listeners.delete(listener);
    };
  }

  get = (id: string) => this.known.get(id) ?? "";

  private async ask() {
    this.timer = undefined;
    const ids = [...this.wanted].slice(0, atOnce);
    for (const id of ids) this.wanted.delete(id);
    if (this.wanted.size > 0) {
      this.timer = setTimeout(() => void this.ask(), pause);
    }
    let found: Record<string, string>;
    try {
      const query = `?ids=${ids.map(encodeURIComponent).join()}`;
      const path = `/photos${query}`;
      found = (await sendAs<UserPhotos>(this.account, "GET", path)).items;
    } catch {
      return; // What shows them next asks again.
    }
    if (this.known.size > maxKept) this.known.clear();
    for (const id of ids) {
      this.known.set(id, Object.hasOwn(found, id) ? (found[id] ?? "") : "");
    }
    for (const listener of this.listeners) listener();
  }
}

/** By the id of the connection. */
const all = new Map<string, Photos>();

const nothing = () => () => {};
const none = () => "";

/** The URL of a user's photo, or "" as long as it is not known. */
export function usePhoto(id: string | undefined): string {
  const { current } = useAccounts();
  let photos: Photos | undefined;
  if (current && id && !current.can.photosByName) {
    photos = all.get(current.id) ?? new Photos(current);
    all.set(current.id, photos);
  }
  const listen = useCallback(
    (listener: () => void) =>
      photos && id ? photos.listen(id, listener) : nothing(),
    [photos, id],
  );
  return useSyncExternalStore(
    listen,
    () => (photos && id ? photos.get(id) : ""),
    none,
  );
}
