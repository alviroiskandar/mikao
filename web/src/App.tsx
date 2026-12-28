import { useEffect, useLayoutEffect, useRef } from "react";

import { AccountNavigation } from "./AccountNavigation";
import { AccountSwitcher } from "./AccountSwitcher";
import {
  AccountsContext,
  accountPath,
  forgetAccounts,
  isAnythingKept,
  noticeReader,
} from "./accounts";
import { send } from "./api";
import { ActionButton } from "./Form";
import { KeptContext } from "./kept";
import { Link, NavigationProvider, ReaderContext } from "./Link";
import { StreamContext, useDocumentStream } from "./live/context";
import { useNavigation } from "./navigation";
import { AccountPath } from "./notes/account";
import { NoteChanges } from "./notes/changes";
import type { Reader, View } from "./pagedata.gen";
import { type Head, headOf, PageContent } from "./pages";
import { ThemePicker } from "./ThemePicker";
import { UnreadContext, useUnreadCounts } from "./unread";
import { forgetUnsent } from "./unsent";

interface Props {
  view: View;
  /** Loads a document, as opposed to changing the page in place. */
  leave?: (href: string) => void;
  /** Whether to ask for unread notifications, as in a browser. */
  counts?: boolean;
  /** Whether to have mikao tell what happens, as in a browser. */
  live?: boolean;
}

export function App({
  view: initial,
  leave = loadDocument,
  counts = false,
  live = false,
}: Props) {
  const { view, visit, kept, loading, navigate, reload } = useNavigation(
    initial,
    leave,
  );
  const stream = useDocumentStream(view, live);
  const unread = useUnreadCounts(view, counts, stream);
  const main = useRef<HTMLElement>(null);

  // Before the effects of the page, which may read what is kept.
  useLayoutEffect(() => noticeReader(view), [view]);
  useEffect(() => applyHead(headOf(view)), [view]);
  useEffect(() => {
    if (view === initial) return;
    // It named the page the document was loaded for.
    document.querySelector("link[rel=canonical]")?.remove();
    // Screen readers and the keyboard continue at the new page.
    main.current?.focus({ preventScroll: true });
  }, [view, initial]);

  return (
    <NavigationProvider value={{ navigate, reload, leave }}>
      <AccountsContext value={{ current: view.account, all: view.accounts }}>
        <StreamContext value={stream}>
          <UnreadContext value={unread}>
            <header>
              <Link className="brand" href="/">
                mikao
              </Link>
              <AccountSwitcher />
              <Account user={view.user} leave={leave} />
              <ThemePicker initial={initial.theme} />
            </header>
            <AccountPath value={view.account ? accountPath(view.account) : ""}>
              {view.account?.state === "active" && (
                <AccountNavigation page={view.page} />
              )}
              <main ref={main} tabIndex={-1} aria-busy={loading}>
                <ReaderContext value={view.user}>
                  <KeptContext value={kept}>
                    <NoteChanges key={visit} page={view.page}>
                      <PageContent page={view.page} />
                    </NoteChanges>
                  </KeptContext>
                </ReaderContext>
              </main>
            </AccountPath>
          </UnreadContext>
        </StreamContext>
      </AccountsContext>
    </NavigationProvider>
  );
}

function Account({
  user,
  leave,
}: { user: Reader | null } & Required<Pick<Props, "leave">>) {
  if (user === null) return <Link href="/login">Log in</Link>;
  const [section] = user.administration;
  return (
    <>
      {section && <Link href={section.path}>Administration</Link>}
      <Link href="/settings/account">{user.name}</Link>
      <ActionButton
        action={async () => {
          if (
            isAnythingKept() &&
            !confirm(
              "Log out? The drafts of all your accounts in this browser will be deleted.",
            )
          ) {
            return;
          }
          await send("POST", "/logout");
          forgetAccounts();
          forgetUnsent();
          // A document, so that nothing private is left in this one.
          leave("/");
        }}
      >
        Log out
      </ActionButton>
    </>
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
