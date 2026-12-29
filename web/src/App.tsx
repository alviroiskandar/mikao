import { useEffect, useLayoutEffect, useRef, useState } from "react";

import { AccountsContext, accountPath, noticeReader } from "./accounts";
import { CacheContext, PageCache } from "./cache";
import { Frame } from "./frame/Frame";
import { KeptContext } from "./kept";
import { NavigationProvider, ReaderContext } from "./Link";
import { StreamContext, useDocumentStream } from "./live/context";
import { LoadedContext } from "./loaded";
import { useNavigation } from "./navigation";
import { AccountPath } from "./notes/account";
import { NoteChanges } from "./notes/changes";
import { NoteMemory, NoteMemoryContext } from "./notes/memory";
import type { View } from "./pagedata.gen";
import { type Head, headOf, PageContent } from "./pages";
import { usePreload } from "./preload";
import { UnreadContext, useUnreadCounts } from "./unread";

interface Props {
  view: View;
  /** Loads a document, as opposed to changing the page in place. */
  leave?: (href: string) => void;
  /** Whether to ask for unread notifications, as in a browser. */
  counts?: boolean;
  /** Whether to have mikao tell what happens, as in a browser. */
  live?: boolean;
  /** Whether to load pages before the reader goes there, as in a browser. */
  ahead?: boolean;
}

export function App({
  view: initial,
  leave = loadDocument,
  counts = false,
  live = false,
  ahead = false,
}: Props) {
  const [cache] = useState(() => new PageCache());
  const { view, visit, turn, kept, loaded, loading, isHidden, ...navigation } =
    useNavigation(initial, leave, cache);
  usePreload(view, cache, ahead);
  const stream = useDocumentStream(view, live);
  const unread = useUnreadCounts(view, counts, stream);
  const main = useRef<HTMLElement>(null);
  const [notes] = useState(() => new NoteMemory());

  // Before the effects of the page, which may read what is kept.
  useLayoutEffect(() => noticeReader(view), [view]);
  // After the first of these, which may forget what other documents have kept.
  useLayoutEffect(() => notes.listen(), [notes]);
  useLayoutEffect(() => cache.listen(), [cache]);
  useEffect(() => applyHead(headOf(view)), [view]);
  useEffect(() => {
    if (view === initial) return;
    // It named the page the document was loaded for.
    document.querySelector("link[rel=canonical]")?.remove();
  }, [view, initial]);
  useEffect(() => {
    // Screen readers and the keyboard continue at the new page.
    if (turn > 0) main.current?.focus({ preventScroll: true });
  }, [turn]);

  return (
    <NavigationProvider value={{ ...navigation, leave }}>
      <AccountsContext value={{ current: view.account, all: view.accounts }}>
        <StreamContext value={stream}>
          <UnreadContext value={unread}>
            <AccountPath value={view.account ? accountPath(view.account) : ""}>
              <Frame view={view} theme={initial.theme}>
                <main ref={main} tabIndex={-1} aria-busy={loading}>
                  <ReaderContext value={view.user}>
                    <CacheContext value={cache}>
                      <KeptContext value={kept}>
                        <LoadedContext value={loaded}>
                          <NoteMemoryContext value={notes}>
                            {!isHidden && (
                              <NoteChanges key={visit}>
                                <PageContent page={view.page} />
                              </NoteChanges>
                            )}
                          </NoteMemoryContext>
                        </LoadedContext>
                      </KeptContext>
                    </CacheContext>
                  </ReaderContext>
                </main>
              </Frame>
            </AccountPath>
          </UnreadContext>
        </StreamContext>
      </AccountsContext>
    </NavigationProvider>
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
