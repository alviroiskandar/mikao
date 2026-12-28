import { useEffect, useRef } from "react";

import { Link, NavigateProvider } from "./Link";
import { useNavigation } from "./navigation";
import type { View } from "./pagedata.gen";
import { type Head, headOf, PageContent } from "./pages";
import { ThemePicker } from "./ThemePicker";

interface Props {
  view: View;
  /** Loads a document, as opposed to changing the page in place. */
  leave?: (href: string) => void;
}

export function App({ view: initial, leave = loadDocument }: Props) {
  const { view, loading, navigate } = useNavigation(initial, leave);
  const main = useRef<HTMLElement>(null);

  useEffect(() => applyHead(headOf(view.page)), [view]);
  useEffect(() => {
    if (view === initial) return;
    // It named the page the document was loaded for.
    document.querySelector("link[rel=canonical]")?.remove();
    // Screen readers and the keyboard continue at the new page.
    main.current?.focus({ preventScroll: true });
  }, [view, initial]);

  return (
    <NavigateProvider value={navigate}>
      <header>
        <Link className="brand" href="/">
          mikao
        </Link>
        <ThemePicker initial={initial.theme} />
      </header>
      <main ref={main} tabIndex={-1} aria-busy={loading}>
        <PageContent page={view.page} />
      </main>
    </NavigateProvider>
  );
}

function loadDocument(href: string) {
  // After going back, the URL is already the wanted one. Assigning it
  // again would do nothing but scroll if it has a fragment.
  if (href === location.href) location.reload();
  else location.assign(href);
}

function applyHead({ title, description }: Head) {
  document.title = title;
  let meta = document.querySelector<HTMLMetaElement>("meta[name=description]");
  if (description === undefined) {
    meta?.remove();
    return;
  }
  if (meta === null) {
    meta = document.createElement("meta");
    meta.name = "description";
    document.head.append(meta);
  }
  meta.content = description;
}
