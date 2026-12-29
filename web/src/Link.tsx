import {
  type ComponentProps,
  createContext,
  type MouseEvent,
  useContext,
} from "react";

import type { Reader } from "./pagedata.gen";

export interface Navigation {
  /**
   * Shows another page in place. One that was shown before is as the reader
   * left it, unless they want it anew.
   */
  navigate: (href: string, options?: { anew?: boolean }) => void;
  /** Gets the data of the page that is shown again. */
  reload: () => void;
  /**
   * Gets the page anew, and keeps it if that fails: then it throws an ApiError.
   * Where it is missing, reload does.
   */
  refresh?: () => Promise<void>;
  /** Loads a document, as opposed to changing the page in place. */
  leave: (href: string) => void;
}

const NavigationContext = createContext<Navigation>({
  navigate: () => {},
  reload: () => {},
  leave: () => {},
});
export const NavigationProvider = NavigationContext.Provider;
export const useNavigate = () => useContext(NavigationContext);

/** Who looks at the page, or null if nobody is logged in. */
export const ReaderContext = createContext<Reader | null>(null);

/** What identifies a page: the URL without origin and fragment. */
export const pathOf = (url: URL | Location) => url.pathname + url.search;

interface LinkProps extends ComponentProps<"a"> {
  /**
   * What to do instead of showing the other page. The browser still goes
   * there without the script, or to open it in a tab.
   */
  follow?: (href: string) => void;
  /** Whether the page begins anew, also if it was shown before. */
  anew?: boolean;
}

/** A link to another page of mikao, followed without a document load. */
export function Link({
  href,
  onClick,
  follow,
  anew = false,
  ...props
}: LinkProps) {
  const { navigate } = useNavigate();
  const go = follow ?? ((to: string) => navigate(to, { anew }));

  function click(event: MouseEvent<HTMLAnchorElement>) {
    onClick?.(event);
    const link = event.currentTarget;
    if (
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey ||
      (link.target !== "" && link.target !== "_self") ||
      link.origin !== location.origin ||
      // Left to the browser: a fragment of the page that is shown.
      (link.hash !== "" && pathOf(new URL(link.href)) === pathOf(location))
    ) {
      return;
    }
    event.preventDefault();
    go(link.href);
  }

  return <a {...props} href={href} onClick={click} />;
}
