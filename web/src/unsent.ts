import { createContext, useContext, useEffect } from "react";

/** What was written and not sent, with the part of the page it is in. */
const unsent = new Map<object, object>();

const wholePage = {};
/**
 * Something of one's own for each part of a page in which one goes from page
 * to page, such as a column. Otherwise it is the page.
 */
export const PartContext = createContext<object>(wholePage);

const ask = (event: BeforeUnloadEvent) => event.preventDefault();

function forget(what: object) {
  unsent.delete(what);
  if (unsent.size === 0) removeEventListener("beforeunload", ask);
}

/**
 * Has the reader asked before they leave the page, as long as something on
 * it is unsent. The browser asks in its own words if the document goes.
 */
export function useUnsent(is: boolean) {
  const part = useContext(PartContext);
  useEffect(() => {
    if (!is) return;
    const what = {};
    unsent.set(what, part);
    addEventListener("beforeunload", ask);
    return () => forget(what);
  }, [is, part]);
}

/** Whether something is unsent on the page, or in one part of it. */
export const hasUnsent = (part?: object) =>
  part === undefined ? unsent.size > 0 : [...unsent.values()].includes(part);

/**
 * Asks before another page is shown in place of one with unsent text, or in
 * one part of it.
 */
export const mayLeave = (part?: object) =>
  !hasUnsent(part) ||
  confirm(
    "You have not posted what you wrote on this page. It is kept as a draft, but uploads that are running will be cancelled. Leave the page?",
  );

/** Lets the reader leave without a question, as after a logout. */
export function forgetUnsent() {
  for (const what of [...unsent.keys()]) forget(what);
}
