import { useCallback, useEffect, useRef, useState } from "react";

import type { DraftFile } from "../draft";
import type { Frame } from "./frame";
import { type Picture, readPicture } from "./picture";

/** What the page has of an attachment, as long as it is not loaded again. */
export interface Photo {
  source: File;
  /** Null as long as it is not read, and if it cannot be. */
  picture: Picture | null;
  /** What it was before it was cropped, or null. */
  whole: Whole | null;
  /** What was cut out last, to begin with when one does it again. */
  cut: Cut | null;
  /** Whether the browser had to make the part that was cut out smaller. */
  smaller: boolean;
  /** Why it was not cropped, or nothing. */
  problem: string;
}

/** A photo that is there as a whole, also in the drive of the account. */
export interface Whole {
  file: DraftFile["file"];
  source: File;
  picture: Picture | null;
}

export interface Cut {
  frame: Frame;
  /** The width for a height of 1, or 0 for any. */
  ratio: number;
}

/** Keeps the files that were chosen, by the keys of the attachments. */
export function usePhotos() {
  const all = useRef(new Map<string, Photo>());
  const gone = useRef(false);
  const [, setVersion] = useState(0);
  const changed = useCallback(() => setVersion((last) => last + 1), []);

  useEffect(() => {
    const { current } = all;
    gone.current = false;
    return () => {
      gone.current = true;
      for (const { picture, whole } of current.values()) {
        picture?.small.close();
        whole?.picture?.small.close();
      }
      current.clear();
    };
  }, []);

  function change(key: string, changes: Partial<Photo>) {
    const last = all.current.get(key);
    if (last === undefined) return;
    all.current.set(key, { ...last, ...changes });
    changed();
  }

  /** Takes a file for an attachment, and reads it for showing it. */
  async function put(
    key: string,
    source: File,
    known: Partial<Pick<Photo, "whole" | "cut" | "picture" | "smaller">> = {},
  ) {
    const { whole = null, cut = null, smaller = false } = known;
    const last = all.current.get(key);
    if (last?.picture && last.picture !== whole?.picture) {
      last.picture.small.close();
    }
    const picture = known.picture ?? null;
    const now = { source, picture, whole, cut, smaller, problem: "" };
    all.current.set(key, now);
    changed();
    if (picture !== null) return;
    await read(key, source);
  }
  async function read(key: string, source: File) {
    const picture = await readPicture(source);
    if (picture === null) return;
    if (gone.current || all.current.get(key)?.source !== source) {
      picture.small.close();
    } else change(key, { picture });
  }

  return {
    get: (key: string) => all.current.get(key),
    put,
    change,
    /** Shows the whole photo again. */
    restore(key: string) {
      const last = all.current.get(key);
      if (!last?.whole) return;
      last.picture?.small.close();
      const { source, picture } = last.whole;
      const rest = { whole: null, smaller: false, problem: "" };
      change(key, { source, picture, ...rest });
    },
    drop(key: string) {
      const last = all.current.get(key);
      last?.picture?.small.close();
      last?.whole?.picture?.small.close();
      if (all.current.delete(key)) changed();
    },
    keys: () => [...all.current.keys()],
  };
}
export type Photos = ReturnType<typeof usePhotos>;
