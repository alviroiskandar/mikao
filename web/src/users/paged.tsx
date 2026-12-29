import { ChevronDown, ChevronRight } from "lucide-react";
import { useContext } from "react";

import { accountApi, useAccounts } from "../accounts";
import { send } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link } from "../Link";
import { AccountPath } from "../notes/account";
import type { MisskeyUser } from "../pagedata.gen";

interface Part<T> {
  items: T[];
  /** Asks for what follows; null at the end. */
  next: string | null;
}

/** Beyond it, the link leads to a page of its own. */
const maxItems = 300;

/**
 * A list of users that goes on in one direction. Its part in the page is
 * the first; source is where the JSON API of the account has the others.
 */
export function usePaged<T extends { user: MisskeyUser }>(
  page: Part<T>,
  source: string,
) {
  const { current } = useAccounts();
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("users", { page, list: page });
  const list = kept.page === page ? kept.list : page;

  async function load() {
    const asked = list.next;
    if (current === null || asked === null) return;
    const found = await send<Part<T>>(
      "GET",
      `${accountApi(current)}${source}?after=${encodeURIComponent(asked)}`,
    );
    setKept((last) => {
      const now = last.page === page ? last.list : page;
      return now.next === asked ? { page, list: joined(now, found) } : last;
    });
  }
  return { list, load };
}

/** The list may have moved on, so that a part repeats some users. */
function joined<T extends { user: MisskeyUser }>(
  list: Part<T>,
  found: Part<T>,
): Part<T> {
  const known = new Set(list.items.map(({ user }) => user.id));
  const fresh = found.items.filter(({ user }) => !known.has(user.id));
  return { items: [...list.items, ...fresh], next: found.next };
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
  const href = `${base}${path}?after=${encodeURIComponent(list.next)}`;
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
