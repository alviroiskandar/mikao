import { useEffect, useRef } from "react";

let marks = 0;

/**
 * Has going back close what is open over the page. It adds an entry to the
 * history with the name of the one before: useNavigation takes two entries
 * with the same name for the same page, and stays there. The entry goes
 * again if something else closes it.
 */
export function useBack(close: () => void) {
  const latest = useRef(close);
  useEffect(() => {
    latest.current = close;
  });
  useEffect(() => {
    // Other documents may have left marks in the history.
    const mark = `${Date.now()}-${++marks}`;
    const isShown = () => history.state?.over === mark;
    // The browser would scroll to where the page was when this opened, but
    // new notes may have come above since.
    history.scrollRestoration = "manual";
    history.pushState({ ...history.state, over: mark }, "");
    const back = () => {
      if (!isShown()) latest.current();
    };
    addEventListener("popstate", back);
    return () => {
      removeEventListener("popstate", back);
      if (isShown()) history.back();
    };
  }, []);
}
