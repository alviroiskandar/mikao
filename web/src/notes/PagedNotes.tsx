import {
  ArrowUp,
  ChevronDown,
  ChevronUp,
  MessageSquareDashed,
} from "lucide-react";
import {
  type ReactNode,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { useAccounts } from "../accounts";
import { sendAs } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link, useNavigate } from "../Link";
import { NewAbove, useAbove } from "../live/NewAbove";
import { PageHead, Refresh } from "../live/PageHead";
import { useFollowTop } from "../live/useFollowTop";
import { pace, useNewest } from "../live/useNewest";
import { useLoaded } from "../loaded";
import type { Note, NotePage, TimelineName } from "../pagedata.gen";
import {
  isAtTop,
  isFollowing,
  isInUse,
  isNeeded,
  useScroller,
} from "../position";
import { useStill } from "../useStill";
import { useWords } from "../words";
import { AccountPath } from "./account";
import {
  listOf,
  type NoteList,
  withAnswer,
  withArrived,
  withNewer,
  withOlder,
} from "./list";
import { NoteItem } from "./NoteItem";
import { count } from "./Poll";
import { useOldNotes } from "./useOldNotes";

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

/** Returns null to leave the list as it is. */
type Edit = (list: NoteList) => NoteList | null;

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
  const loaded = useLoaded();
  /** Whether the list goes on with what was loaded, which goOn adds below. */
  const goesOn = loaded.goesOn && kept.page !== page;
  const list = kept.page === page || goesOn ? kept.list : listOf(page);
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
  function change(edit: Edit): boolean {
    if (latest.current.page !== page) return true; // That one is gone.
    return changeLatest(edit);
  }
  /** Does it even if the page has been loaded again since. */
  function changeLatest(edit: Edit, still?: "always"): boolean {
    const next = edit(latest.current.list);
    if (next === null) return false;
    if (next !== latest.current.list) {
      holdStill(still);
      latest.current = { ...latest.current, list: next };
      setKept(latest.current);
    }
    return true;
  }

  async function ask(query: string): Promise<NotePage> {
    if (current === null) return { items: [], next: null, newer: null };
    return sendAs<NotePage>(current, "GET", source + query);
  }

  const top = useRef<HTMLDivElement>(null);
  const { above, addAbove, clearAbove } = useAbove(top);
  const lacksSome = useRef(false);
  const newest = useNewest<Note>({
    // What came meanwhile is about to be there.
    on: first && current !== null && !loaded.isAsking,
    streams: timeline !== undefined && current?.can.live === true,
    timeline: timeline ?? null,
    data: page,
    lacksSome: () => lacksSome.current,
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
    beforeChange: () => holdStill(),
  });
  useFollowTop(newest.state);
  /** Is change for what comes by itself. */
  function addNew(edit: Edit): boolean {
    const known = new Set(latest.current.list.notes.map(({ id }) => id));
    const isSeen = isFollowing(scroller.current);
    const done = change(edit);
    if (isSeen) return done;
    addAbove(
      latest.current.list.notes.filter(({ id }) => !known.has(id)).length,
    );
    return done;
  }

  const renewing = {
    // The server may not have the last ones in its lists yet.
    keepsNewer: !first || loaded.pause < pace.lag,
    isInUse: (id: string) => isInUse(id, scroller.current),
    isNeeded: isUsed,
  };
  const { old, setOld } = useOldNotes({
    notes: list.notes,
    async renew(after) {
      const found = await ask(
        after === null ? "" : `?until=${encodeURIComponent(after)}`,
      );
      let left: string[] | null = null;
      change((last) => {
        const next = withAnswer(last, found, after, {
          ...renewing,
          keepsNewer: after === null && renewing.keepsNewer,
        });
        left = next?.old ?? null;
        return next?.list ?? last;
      });
      return left;
    },
  });
  /** Goes on with what the server has now, after coming back to the page. */
  function goOn() {
    const last = kept.list;
    const isTop = first && isAtTop(scroller.current);
    let next = withAnswer(last, page, null, renewing);
    lacksSome.current = false;
    if (next === null) {
      // There is more between. Whoever reads further down goes on there.
      const isFree = !last.notes.some(({ id }) => renewing.isInUse(id));
      lacksSome.current = !(isTop && isFree);
      next = lacksSome.current
        ? { list: last, old: last.notes.map(({ id }) => id) }
        : { list: listOf(page), old: [] };
    }
    if (!isTop) {
      const known = new Set(last.notes.map(({ id }) => id));
      const begin = next.list.notes.findIndex(({ id }) => known.has(id));
      holdStill();
      addAbove(Math.max(begin, 0));
    }
    latest.current = { page, list: next.list };
    setKept(latest.current);
    setOld(new Set(next.old));
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each page
  useLayoutEffect(() => {
    if (goesOn) {
      goOn();
      return;
    }
    lacksSome.current = false;
    if (old.size > 0) setOld(new Set());
    if (kept.page !== page) {
      setKept({ page, list: listOf(page) });
      clearAbove();
    }
  }, [page]);

  /** Loads a part and adds it; end is the end of the list it goes to. */
  async function load(end: "since" | "until", asked: string) {
    const found = await ask(`?${end}=${encodeURIComponent(asked)}`);
    const add = end === "since" ? withNewer : withOlder;
    // Both take only what belongs to the end that the list has by then.
    changeLatest((last) => add(last, found, asked), "always");
    if (end === "until") return;
    const added = found.items.length;
    setNews(
      added === 0
        ? "There is nothing newer."
        : `${count(added, `newer ${note}`)} above.`,
    );
    if (newest.state === "behind") newest.resume();
  }

  const { newer, older } = list;
  // Nobody has to ask for what comes by itself, unless it does not come.
  const mayAsk =
    !first || newest.fails || newest.state === "behind" || list.cut;
  return (
    <>
      <PageHead
        heading={heading}
        live={newest.state === "live"}
        what={`${note}s`}
      >
        <Refresh href={first ? href : ""}>{`Look for ${note}s`}</Refresh>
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
            anew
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
          There are more new {note}s than mikao adds by itself, so none are
          added now.
        </p>
      )}
      {page.preparing && (
        <p className="notice">
          The server is still putting this timeline together, as it does for
          accounts that were not used for long. Look again in a minute.
        </p>
      )}
      <NewAbove above={above} what={`new ${note}`} />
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
