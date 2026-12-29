import "@fontsource/stix-two-math";
import {
  memo,
  type ReactNode,
  useEffect,
  useMemo,
  useSyncExternalStore,
} from "react";

import "./formula.css";
import type { read as Read } from "./latex";

// What reads LaTeX is as large as half of the rest of the script, so browsers
// load it with the first formula. The renderer has it from the start.

let read: typeof Read | null = null;
let loading: Promise<void> | null = null;
const waiting = new Set<() => void>();

/** Lets formulas show as such. */
export function provideLatex(latex: { read: typeof Read }) {
  read = latex.read;
  for (const tell of waiting) tell();
}

/** Loads what provideLatex needs. If that fails, sources show instead. */
export function loadLatex(): Promise<void> {
  loading ??= import("./latex").then(provideLatex, () => {
    // The next formula tries again.
    loading = null;
  });
  return loading;
}

function subscribe(tell: () => void) {
  waiting.add(tell);
  return () => void waiting.delete(tell);
}
const current = () => read;

interface Props {
  source: string;
  /** Whether it stands on lines of its own. */
  block: boolean;
  /** Shows it if it is no formula, or one that takes too much. */
  children: ReactNode;
}

/** A formula in LaTeX. */
export const Formula = memo(function Formula({
  source,
  block,
  children,
}: Props) {
  const reader = useSyncExternalStore(subscribe, current, current);
  useEffect(() => {
    if (reader === null) void loadLatex();
  }, [reader]);
  const tree = useMemo(
    () => reader?.(source, block) ?? null,
    [reader, source, block],
  );
  if (tree === null) return children;
  return (
    // Spans, as it can be part of a paragraph.
    <span className={block ? "formula formula-block" : "formula"} dir="ltr">
      {tree}
    </span>
  );
});
