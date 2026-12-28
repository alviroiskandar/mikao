import { useEffect } from "react";

/** What is written on the page and was not sent, one for each composer. */
const unsent = new Set<object>();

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
  useEffect(() => {
    if (!is) return;
    const what = {};
    unsent.add(what);
    addEventListener("beforeunload", ask);
    return () => forget(what);
  }, [is]);
}

/** Asks before another page is shown in place of one with unsent text. */
export const mayLeave = () =>
  unsent.size === 0 ||
  confirm(
    "You have not posted what you wrote on this page. It is kept as a draft, but uploads that are running will be cancelled. Leave the page?",
  );

/** Lets the reader leave without a question, as after a logout. */
export function forgetUnsent() {
  for (const what of unsent) forget(what);
}
