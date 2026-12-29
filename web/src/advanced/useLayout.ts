import { useEffect, useRef, useState } from "react";

import { ApiError, send } from "../api";
import { useNavigate } from "../Link";
import type { ColumnLayout } from "../pagedata.gen";
import type { Change } from "./layout";

const path = "/me/columns";

const apply = (layout: ColumnLayout, changes: Change[]) =>
  changes.reduce((now, change) => change(now), layout);

/**
 * Holds the layout. A change shows at once and is stored in the background.
 * If another tab was faster, the change is made again to what is there now, so
 * that neither undoes what the other one did.
 */
export function useLayout(
  initial: ColumnLayout,
  /** Is called right before other columns show, or in another order. */
  beforeChange: () => void,
) {
  const { leave } = useNavigate();
  const [layout, setLayoutNow] = useState(initial);
  const before = useRef(beforeChange);
  useEffect(() => {
    before.current = beforeChange;
  });
  const shown = useRef(JSON.stringify(initial.places));
  const [setLayout] = useState(() => (next: ColumnLayout) => {
    // An answer of mikao mostly says what shows already.
    const places = JSON.stringify(next.places);
    if (places !== shown.current) before.current();
    shown.current = places;
    setLayoutNow(next);
  });
  const [problem, setProblem] = useState("");
  // What mikao has, and what it does not know yet.
  const stored = useRef(initial);
  const changes = useRef<Change[]>([]);
  const running = useRef(false);
  /** What shows, but is not to be stored yet. */
  const tried = useRef<Change | null>(null);

  function show() {
    const now = apply(stored.current, changes.current);
    setLayout(tried.current?.(now) ?? now);
  }
  function tryOut(edit: Change | null) {
    tried.current = edit;
    show();
  }
  function failed(error: unknown) {
    if (!(error instanceof ApiError)) throw error;
    if (error.code === "not_logged_in") leave(location.href);
    else setProblem(error.message);
  }

  async function store() {
    if (running.current) return;
    running.current = true;
    try {
      while (changes.current.length > 0) {
        const sent = [...changes.current];
        const next = apply(stored.current, sent);
        if (next !== stored.current) {
          try {
            stored.current = await send<ColumnLayout>("PUT", path, next);
          } catch (error) {
            const isOld =
              error instanceof ApiError && error.code === "columns_changed";
            if (!isOld) throw error;
            stored.current = await send<ColumnLayout>("GET", path);
            continue;
          }
        }
        changes.current = changes.current.slice(sent.length);
      }
      setProblem("");
    } catch (error) {
      failed(error);
    } finally {
      running.current = false;
      show();
    }
  }

  function change(edit: Change) {
    changes.current = [...changes.current, edit];
    show();
    void store();
  }

  /** Gives up what could not be stored. */
  function undo() {
    changes.current = [];
    setProblem("");
    show();
  }

  // Another tab or device may have changed it while nobody looked here.
  useEffect(() => {
    async function look() {
      if (document.hidden || running.current || changes.current.length > 0) {
        return;
      }
      try {
        const now = await send<ColumnLayout>("GET", path);
        if (running.current || now.version <= stored.current.version) return;
        stored.current = now;
        setLayout(now);
      } catch (error) {
        // The columns themselves tell what is wrong.
        if (!(error instanceof ApiError)) throw error;
      }
    }
    const listen = () => void look();
    document.addEventListener("visibilitychange", listen);
    return () => document.removeEventListener("visibilitychange", listen);
  }, [setLayout]);

  return { layout, change, tryOut, problem, retry: () => void store(), undo };
}
