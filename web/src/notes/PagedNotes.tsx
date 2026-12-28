import { useContext, useState } from "react";

import { accountApi, useAccounts } from "../accounts";
import { send } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link, useNavigate } from "../Link";
import type { NotePage } from "../pagedata.gen";
import { useStill } from "../useStill";
import { AccountPath } from "./account";
import { listOf, withNewer, withOlder } from "./list";
import { NoteItem } from "./NoteItem";
import { count } from "./Poll";

interface Props {
  page: NotePage;
  /** Whether the list begins with this part. */
  first: boolean;
  /** The path of the list's page, below that of the account. */
  path: string;
  /** Under which the JSON API of the account has it. Both take a query. */
  source: string;
  /** Says that there are no notes at all. */
  empty: string;
}

/**
 * Any list of notes that goes on in both directions. The script adds the
 * notes in place; without it, the links lead to the other parts.
 */
export function PagedNotes({ page, first, path, source, empty }: Props) {
  const { current } = useAccounts();
  const { reload } = useNavigate();
  const href = useContext(AccountPath) + path;
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("notes", { page, list: listOf(page) });
  const list = kept.page === page ? kept.list : listOf(page);
  const [news, setNews] = useState("");
  const holdStill = useStill();

  /** Loads a part and adds it; end is the end of the list it goes to. */
  async function load(end: "since" | "until", asked: string) {
    if (current === null) return;
    const query = `?${end}=${encodeURIComponent(asked)}`;
    const found = await send<NotePage>(
      "GET",
      accountApi(current) + source + query,
    );
    const add = end === "since" ? withNewer : withOlder;
    holdStill();
    setKept((last) => ({
      page,
      list: add(last.page === page ? last.list : list, found, asked),
    }));
    if (end === "until") return;
    const added = found.items.length;
    setNews(
      added === 0
        ? "There is nothing newer."
        : `${count(added, "newer note")} above.`,
    );
  }

  const { newer, older } = list;
  return (
    <>
      <div className="pager">
        {newer !== null ? (
          <LoadLink
            href={`${href}?since=${encodeURIComponent(newer)}`}
            load={() => load("since", newer)}
          >
            Show newer notes
          </LoadLink>
        ) : (
          <Link href={href} follow={reload}>
            Look for notes
          </Link>
        )}
        {!first && <Link href={href}>Go to the newest</Link>}
        <span role="status" className="muted">
          {news}
        </span>
      </div>
      {list.notes.length === 0 ? (
        <p>
          {first && older === null ? empty : "There are no notes in this part."}
        </p>
      ) : (
        <ol className="notes">
          {list.notes.map((note) => (
            <li key={note.id} data-anchor={note.id}>
              <NoteItem note={note} />
            </li>
          ))}
        </ol>
      )}
      <div className="pager">
        {older !== null ? (
          <LoadLink
            href={`${href}?until=${encodeURIComponent(older)}`}
            load={() => load("until", older)}
          >
            Show older notes
          </LoadLink>
        ) : (
          list.notes.length > 0 && (
            <span className="muted">There are no older notes.</span>
          )
        )}
      </div>
    </>
  );
}
