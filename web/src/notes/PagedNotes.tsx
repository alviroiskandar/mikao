import {
  ArrowUp,
  ChevronDown,
  ChevronUp,
  MessageSquareDashed,
} from "lucide-react";
import { type ReactNode, useContext, useEffect, useRef, useState } from "react";

import { useAccounts } from "../accounts";
import { sendAs } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link, useNavigate } from "../Link";
import { NewAbove, useAbove } from "../live/NewAbove";
import { LookLink, PageHead } from "../live/PageHead";
import { pace, useLasting, useNewest } from "../live/useNewest";
import type { Note, NotePage, TimelineName } from "../pagedata.gen";
import { isNeeded, useScroller } from "../position";
import { useStill } from "../useStill";
import { useWords } from "../words";
import { AccountPath } from "./account";
import {
  listOf,
  type NoteList,
  withArrived,
  withNewer,
  withOlder,
} from "./list";
import { NoteItem } from "./NoteItem";
import { count } from "./Poll";

interface Props {
  /** The heading of the page, if it is not further up. */
  heading?: ReactNode;
  /** Comes after it. */
  navigation?: ReactNode;
  page: NotePage;
  /** Whether the list begins with this part. */
  first: boolean;
  /** The path of the list's page, below that of the account. */
  path: string;
  /** Under which the JSON API of the account has it. Both take a query. */
  source: string;
  /** Says that there are no notes at all. */
  empty: string;
  /** Says why there are no older notes, if that needs saying. */
  end?: string | undefined;
  /** The timeline that this is, if new notes shall appear by themselves. */
  timeline?: TimelineName;
}

/**
 * Any list of notes that goes on in both directions. The script adds the
 * notes in place; without it, the links lead to the other parts.
 */
export function PagedNotes({
  heading,
  navigation,
  page,
  first,
  path,
  source,
  empty,
  end,
  timeline,
}: Props) {
  const { current } = useAccounts();
  const { reload } = useNavigate();
  const { note } = useWords();
  const href = useContext(AccountPath) + path;
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("notes", { page, list: listOf(page) });
  const list = kept.page === page ? kept.list : listOf(page);
  const [news, setNews] = useState("");
  const holdStill = useStill();
  const scroller = useScroller();
  const isUsed = (id: string) => isNeeded(id, scroller.current);

  // The list with all changes, also those that do not show yet.
  const latest = useRef({ page, list });
  useEffect(() => {
    latest.current = { page, list };
  });
  /** Changes the list that belongs to the page, unless edit returns null. */
  function change(edit: (list: NoteList) => NoteList | null): boolean {
    if (latest.current.page !== page) return true; // That one is gone.
    const next = edit(latest.current.list);
    if (next === null) return false;
    if (next !== latest.current.list) {
      holdStill();
      latest.current = { page, list: next };
      setKept(latest.current);
    }
    return true;
  }

  async function ask(query: string): Promise<NotePage> {
    if (current === null) return { items: [], next: null, newer: null };
    return sendAs<NotePage>(current, "GET", source + query);
  }

  // What one comes back to stays as one left it, until one asks for more.
  const [shown, setShown] = useKept<NotePage | null>("shown before", null);
  const [cameBackTo] = useState(shown);
  useEffect(() => setShown(page), [page, setShown]);
  const [wantsMore, setWantsMore] = useState(false);
  const top = useRef<HTMLDivElement>(null);
  const { above, addAbove } = useAbove(top);
  /** Whether new notes are added without anybody asking. */
  const addsThem =
    timeline !== undefined &&
    first &&
    (cameBackTo !== page || wantsMore) &&
    current?.can.live === true;
  const newest = useNewest<Note>({
    on: addsThem,
    timeline: timeline ?? null,
    data: page,
    pick: (message) =>
      message.type === "note" && message.timeline === timeline
        ? message.note
        : null,
    idOf: ({ id }) => id,
    async loadNewer() {
      const asked = latest.current.list.newer;
      const found = await ask(
        asked === null ? "" : `?since=${encodeURIComponent(asked)}`,
      );
      const fits = addNew((last) => {
        const next = withNewer(last, found, asked);
        const left = new Set(next.notes.map(({ id }) => id));
        const isLost = ({ id }: Note) => !left.has(id) && isUsed(id);
        return last.notes.some(isLost) ? null : next;
      });
      if (!fits) return "no room";
      return asked === null ? "all" : found.items.map(({ id }) => id);
    },
    add: (arrived, caughtUp) =>
      addNew((last) => withArrived(last, arrived, isUsed, caughtUp)),
    beforeChange: holdStill,
  });
  /** Is change for what comes by itself. */
  function addNew(edit: (list: NoteList) => NoteList | null): boolean {
    const known = new Set(latest.current.list.notes.map(({ id }) => id));
    const done = change(edit);
    addAbove(
      latest.current.list.notes.filter(({ id }) => !known.has(id)).length,
    );
    return done;
  }

  /** Loads a part and adds it; end is the end of the list it goes to. */
  async function load(end: "since" | "until", asked: string) {
    const found = await ask(`?${end}=${encodeURIComponent(asked)}`);
    const add = end === "since" ? withNewer : withOlder;
    change((last) => add(last, found, asked));
    if (end === "until") return;
    const added = found.items.length;
    setNews(
      added === 0
        ? "There is nothing newer."
        : `${count(added, `newer ${note}`)} above.`,
    );
    setWantsMore(true);
    if (newest.state === "behind") newest.resume();
  }

  const { newer, older } = list;
  // Nobody has to ask for what comes by itself, unless it does not come.
  const isStuck = useLasting(
    newest.state === "waiting",
    pace.patience,
    // At the very top, the button would come to stand above the screen.
    () => (scroller.current?.scrollTop ?? scrollY) > 0 && holdStill(),
  );
  const mayAsk = !addsThem || isStuck || newest.state === "behind" || list.cut;
  return (
    <>
      <PageHead heading={heading} live={newest.state === "live"} what="notes">
        {first && (
          <LookLink href={href} follow={reload}>{`Look for ${note}s`}</LookLink>
        )}
      </PageHead>
      {navigation}
      <div className="pager">
        {newer !== null && mayAsk && (
          <LoadLink
            href={`${href}?since=${encodeURIComponent(newer)}`}
            load={() => load("since", newer)}
          >
            <ChevronUp />
            {`Show newer ${note}s`}
          </LoadLink>
        )}
        {(!first || newest.state === "behind") && (
          <Link
            className="button"
            href={href}
            {...(first && { follow: reload })}
          >
            <ArrowUp />
            Go to the newest
          </Link>
        )}
        <span role="status" className="muted">
          {news}
        </span>
      </div>
      {newest.state === "behind" && (
        <p className="notice">
          There are more new notes than mikao adds by itself, so none are added
          now.
        </p>
      )}
      {page.preparing && (
        <p className="notice">
          The server is still putting this timeline together, as it does for
          accounts that were not used for long. Look again in a minute.
        </p>
      )}
      <NewAbove above={above} what="new note" />
      <div ref={top} />
      {list.notes.length === 0 ? (
        !page.preparing && (
          <div className="nothing">
            <MessageSquareDashed />
            <p>
              {first && older === null
                ? empty
                : `There are no ${note}s in this part.`}
            </p>
          </div>
        )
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
            <ChevronDown />
            {`Show older ${note}s`}
          </LoadLink>
        ) : (
          list.notes.length > 0 && (
            <span className="muted">{`There are no older ${note}s.`}</span>
          )
        )}
        {older === null && end && !page.preparing && (
          <span className="muted">{end}</span>
        )}
      </div>
    </>
  );
}
