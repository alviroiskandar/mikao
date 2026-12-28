import { useEffect, useRef, useState } from "react";

import { type Navigation, pathOf } from "./Link";
import type { View } from "./pagedata.gen";
import { isKnown } from "./pages";

// Go alone decides which page a URL shows. The browser asks it for the
// view of the next URL instead of keeping a second table of routes.

async function fetchView(href: string, signal: AbortSignal): Promise<View> {
  const url = new URL(href, location.href);
  const response = await fetch(`/api/v1/pages${url.pathname}${url.search}`, {
    signal,
  });
  // The document redirects to the login, or wherever the page is.
  if (response.status === 401 || response.status === 409) {
    throw new Error("page needs a document");
  }
  // Pages such as "not found" come with an error status.
  const view: View = await response.json();
  if (!isKnown(view.page)) {
    throw new Error("page is newer than this script");
  }
  return view;
}

/**
 * Holds the current view and changes it on navigation. Where that fails,
 * the browser loads the document itself, through leave.
 */
export function useNavigation(initial: View, leave: Navigation["leave"]) {
  const [view, setView] = useState(initial);
  // Changes with every page that is visited, and stays if it is reloaded.
  // What was typed or shown on one page must not appear on the next,
  // which may have the same component: that of another user, say.
  const [visit, setVisit] = useState(0);
  const [loading, setLoading] = useState(false);
  const running = useRef<AbortController>(null);
  const shown = useRef("");

  async function show(href: string, how: "follow" | "back" | "reload") {
    running.current?.abort();
    const request = new AbortController();
    running.current = request;
    setLoading(true);
    try {
      const next = await fetchView(href, request.signal);
      if (request.signal.aborted) return;
      if (how === "follow") {
        history.pushState(null, "", href);
        scrollTo(0, 0);
      }
      // After going back, a reload may overtake the request for the page.
      const another = pathOf(location) !== shown.current;
      shown.current = pathOf(location);
      setView(next);
      if (how !== "reload" || another) setVisit((count) => count + 1);
      setLoading(false);
    } catch {
      if (!request.signal.aborted) leave(href);
    }
  }

  const back = useRef(() => {});
  useEffect(() => {
    back.current = () => {
      // Moving between fragments of a page fires popstate too.
      if (pathOf(location) === shown.current) {
        running.current?.abort();
        setLoading(false);
      } else {
        void show(location.href, "back");
      }
    };
  });
  useEffect(() => {
    shown.current = pathOf(location);
    const listener = () => back.current();
    addEventListener("popstate", listener);
    return () => {
      removeEventListener("popstate", listener);
      running.current?.abort();
    };
  }, []);

  return {
    view,
    visit,
    loading,
    navigate: (href: string) => void show(href, "follow"),
    reload: () => void show(location.href, "reload"),
  };
}
