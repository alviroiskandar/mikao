import { type ComponentType, useEffect, useSyncExternalStore } from "react";

import type { Columns as Data } from "../pagedata.gen";

// Only advanced mode needs what its page consists of, so browsers load that
// when it is shown. The renderer has it from the start.

type Component = ComponentType<{ data: Data }>;

let component: Component | null = null;
let loading: Promise<void> | null = null;
let failed = false;
const waiting = new Set<() => void>();

/** Lets the page of columns show. */
export function provideColumns(module: { Columns: Component }) {
  component = module.Columns;
  tellAll();
}

function tellAll() {
  for (const tell of waiting) tell();
}

/** Loads what provideColumns needs. */
export function loadColumns(): Promise<void> {
  loading ??= import("./Columns").then(provideColumns, () => {
    // Another version of mikao has other files, which a document names.
    failed = true;
    tellAll();
  });
  return loading;
}

function subscribe(tell: () => void) {
  waiting.add(tell);
  return () => void waiting.delete(tell);
}
const current = () => component;
const hasFailed = () => failed;

export function ColumnsPage({ data }: { data: Data }) {
  const Columns = useSyncExternalStore(subscribe, current, current);
  useEffect(() => {
    if (Columns === null) void loadColumns();
  }, [Columns]);
  const isGone = useSyncExternalStore(subscribe, hasFailed, hasFailed);
  if (Columns === null) {
    return isGone ? (
      <p className="problem" role="alert">
        The columns could not be loaded.{" "}
        {/* Not a Link, as only a document helps. */}
        <a href="/columns">Try again</a>
      </p>
    ) : (
      <p role="status">Loading...</p>
    );
  }
  return <Columns data={data} />;
}
