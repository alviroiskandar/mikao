import {
  type ComponentProps,
  createContext,
  type MouseEvent,
  useContext,
} from "react";

export type Navigate = (href: string) => void;

const NavigateContext = createContext<Navigate>(() => {});
export const NavigateProvider = NavigateContext.Provider;

/** What identifies a page: the URL without origin and fragment. */
export const pathOf = (url: URL | Location) => url.pathname + url.search;

/** A link to another page of mikao, followed without a document load. */
export function Link({ href, onClick, ...props }: ComponentProps<"a">) {
  const navigate = useContext(NavigateContext);

  function follow(event: MouseEvent<HTMLAnchorElement>) {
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
    navigate(link.href);
  }

  return <a {...props} href={href} onClick={follow} />;
}
