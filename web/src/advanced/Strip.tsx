import type { RefObject } from "react";

import { Avatar } from "../Avatar";
import { hueOf, useAccounts } from "../accounts";
import type { Account, Column } from "../pagedata.gen";
import { UnreadMark, useUnread } from "../unread";
import { titleOfColumn } from "./ColumnFrame";

interface Props {
  columns: { column: Column; account: Account }[];
  /** The ids of those on the screen. */
  now: ReadonlySet<string>;
  /** Has the columns. */
  strip: RefObject<HTMLElement | null>;
}

/** Leads to each column on small screens, which show one at a time. */
export function Strip({ columns, now, strip }: Props) {
  const { all } = useAccounts();
  const { counts } = useUnread();
  if (columns.length < 2) return null;
  // While one goes from one to the next, both are on the screen.
  const current = columns.find(({ column }) => now.has(column.id));
  return (
    <nav className="column-strip" aria-label="Your columns">
      {columns.map(({ column, account }) => {
        const title = titleOfColumn(column, account);
        return (
          <button
            key={column.id}
            type="button"
            className={hueOf(account, all)}
            aria-current={column === current?.column ? "true" : undefined}
            aria-label={`${title} of ${account.address}`}
            onClick={() =>
              strip.current
                ?.querySelector(`[data-column="${column.id}"]`)
                ?.scrollIntoView({ inline: "start", block: "nearest" })
            }
          >
            <Avatar url={account.avatarUrl} />
            <span className="label">{title}</span>
            {column.kind === "notifications" && (
              <UnreadMark count={counts[account.id]?.unread ?? 0} />
            )}
          </button>
        );
      })}
    </nav>
  );
}
