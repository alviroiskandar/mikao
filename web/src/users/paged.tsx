import { ChevronDown, ChevronRight } from "lucide-react";
import { useContext, useLayoutEffect } from "react";

import { useAccounts } from "../accounts";
import { sendAs } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link } from "../Link";
import { useLoaded } from "../loaded";
import { AccountPath } from "../notes/account";
import type { MisskeyUser } from "../pagedata.gen";
import { isAtTop, useScroller } from "../position";
import { useStill } from "../useStill";

interface Part<T> {
  items: T[];
  /** Asks for what follows; null at the end. */
  next: string | null;
}

/** Beyond it, the link leads to a page of its own. */
const maxItems = 300;

interface Options<T> {
  /** Nobody leaves the list while it shows. */
  staysPut?: boolean;
  /** What tells the entries apart, if a user can have several. */
  keyOf?: (item: T) => string;
}

/** Asks for the part of a list that begins after another one. */
const after = (address: string, next: string) =>
  `${address}${address.includes("?") ? "&" : "?"}after=${encodeURIComponent(next)}`;

/**
 * A list of users that goes on in one direction. Its part in the page is
 * the first; source is where the JSON API of the account has the others.
 */
export function usePaged<T extends { user: MisskeyUser }>(
  page: Part<T>,
  source: string,
  { staysPut = false, keyOf = ({ user }) => user.id }: Options<T> = {},
) {
  const { current } = useAccounts();
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("users", { page, list: page });
  const { goesOn } = useLoaded();
  const list = kept.page === page || goesOn ? kept.list : page;
  const holdStill = useStill();
  const scroller = useScroller();
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each page
  useLayoutEffect(() => {
    if (kept.page === page) return;
    if (!goesOn) setKept({ page, list: page });
    else if (staysPut) setKept({ page, list: kept.list });
    else {
      if (!isAtTop(scroller.current)) holdStill();
      setKept({ page, list: renewed(kept.list, page, keyOf) });
    }
  }, [page]);

  async function load() {
    const asked = list.next;
    if (current === null || asked === null) return;
    const found = await sendAs<Part<T>>(current, "GET", after(source, asked));
    setKept((last) =>
      last.list.next === asked
        ? { ...last, list: joined(last.list, found, keyOf) }
        : last,
    );
  }
  return { list, load };
}

/** The list may have moved on, so that a part repeats some users. */
function joined<T extends { user: MisskeyUser }>(
  list: Part<T>,
  found: Part<T>,
  keyOf: (item: T) => string,
): Part<T> {
  const known = new Set(list.items.map(keyOf));
  const fresh = found.items.filter((item) => !known.has(keyOf(item)));
  return { items: [...list.items, ...fresh], next: found.next };
}

/** Has the first part as it is now, and after it what the list had before. */
function renewed<T extends { user: MisskeyUser }>(
  list: Part<T>,
  page: Part<T>,
  keyOf: (item: T) => string,
): Part<T> {
  const known = new Set(page.items.map(keyOf));
  const last = list.items.findLastIndex((item) => known.has(keyOf(item)));
  const rest = list.items.slice(last + 1);
  return last < 0 || page.next === null || rest.length === 0
    ? page
    : { items: [...page.items, ...rest], next: list.next };
}

interface MoreProps {
  list: Part<unknown>;
  load: () => Promise<void>;
  /** The path of the list's page, below that of the account. */
  path: string;
}

export function More({ list, load, path }: MoreProps) {
  const base = useContext(AccountPath);
  if (list.next === null) return null;
  const href = after(`${base}${path}`, list.next);
  return (
    <div className="pager">
      {list.items.length < maxItems ? (
        <LoadLink href={href} load={load}>
          <ChevronDown />
          Show more
        </LoadLink>
      ) : (
        <Link className="button" href={href}>
          Continue on another page
          <ChevronRight />
        </Link>
      )}
    </div>
  );
}
