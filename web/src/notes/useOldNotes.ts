import { useEffect, useRef, useState } from "react";

import { ApiError } from "../api";
import type { Note } from "../pagedata.gen";
import { useScroller } from "../position";

/** How long an old note has to be on the screen before it is asked for. */
const patience = 400;

interface Options {
  /** The list that has them. */
  notes: Note[];
  /**
   * Asks for what follows a note, or for the beginning, and puts it into the
   * list. Returns the ids of the notes after that part, or null if it could not.
   */
  renew: (after: string | null) => Promise<string[] | null>;
}

/**
 * Knows which notes of a list are as they were when the reader left the page.
 * Once they look at some, asks for the part of the list that has them.
 */
export function useOldNotes(options: Options) {
  const [old, setOld] = useState<ReadonlySet<string>>(new Set());
  const scroller = useScroller();
  const latest = useRef(options);
  useEffect(() => {
    latest.current = options;
  });

  useEffect(() => {
    if (old.size === 0) return;
    const onScreen = new Set<string>();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let isOver = false;

    async function look() {
      const { notes, renew } = latest.current;
      const index = notes.findIndex(({ id }) => onScreen.has(id));
      if (index < 0) return;
      const asked = new Set(onScreen);
      let left: string[] | null = null;
      try {
        left = await renew(notes[index - 1]?.id ?? null);
      } catch (error) {
        if (!(error instanceof ApiError)) throw error;
      }
      if (isOver) return;
      const before = new Set(notes.slice(0, index).map(({ id }) => id));
      // Those that were asked for are not asked for again, whatever came.
      setOld(
        new Set(
          [...old].filter(
            (id) =>
              !asked.has(id) &&
              (left === null || before.has(id) || left.includes(id)),
          ),
        ),
      );
    }

    const observer = new IntersectionObserver((entries) => {
      for (const { target, isIntersecting } of entries) {
        const id = (target as HTMLElement).dataset.anchor ?? "";
        if (isIntersecting) onScreen.add(id);
        else onScreen.delete(id);
      }
      clearTimeout(timer);
      if (onScreen.size > 0) timer = setTimeout(() => void look(), patience);
    });
    for (const element of (
      scroller.current ?? document
    ).querySelectorAll<HTMLElement>("[data-anchor]")) {
      if (old.has(element.dataset.anchor ?? "")) observer.observe(element);
    }
    return () => {
      isOver = true;
      clearTimeout(timer);
      observer.disconnect();
    };
  }, [old, scroller]);
  return { old, setOld };
}
