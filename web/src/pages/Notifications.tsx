import {
  ArrowUp,
  Bell,
  CheckCheck,
  ChevronDown,
  ExternalLink,
  Filter,
  UserRoundCheck,
  UserRoundPlus,
} from "lucide-react";
import {
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";

import { useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import { ActionButton, LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link, useNavigate } from "../Link";
import { NewAbove, useAbove } from "../live/NewAbove";
import { PageHead, Refresh } from "../live/PageHead";
import { useFollowTop } from "../live/useFollowTop";
import { useNewest } from "../live/useNewest";
import { useLoaded } from "../loaded";
import { AccountPath } from "../notes/account";
import { External } from "../notes/External";
import { webUrl } from "../notes/url";
import { saysHeldBack } from "../notifications/held";
import {
  listOf,
  type NotificationList,
  withArrived,
  withNewer,
  withOlder,
} from "../notifications/list";
import { NotificationItem } from "../notifications/NotificationItem";
import { whenSeen } from "../notifications/seen";
import type {
  Notifications as Data,
  HeldBack,
  Notification,
  NotificationPage,
  ReadMark,
} from "../pagedata.gen";
import {
  currentPosition,
  isAtTop,
  isFollowing,
  useScroller,
} from "../position";
import { useUnread } from "../unread";
import { useStill } from "../useStill";

/**
 * Beyond this, older ones are on a page of their own, and new ones are not
 * added any more.
 */
const maxItems = 200;

/**
 * The notifications of an account. The reader has seen them when the
 * newest one was on the screen for a moment; then, and not before, they
 * are marked as read. docs/design/06-web.md
 */
export function Notifications({ data }: { data: Data }) {
  const { current } = useAccounts();
  const { leave } = useNavigate();
  const { counts, report } = useUnread();
  const base = useContext(AccountPath);
  const href = `${base}/notifications`;
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("notifications", listOf(data));
  // What one comes back to is as old as when one left it, so it does not tell
  // what is the newest now, and marks nothing.
  const { isOld, isAsking, askedAt, ...loaded } = useLoaded();
  /** Whether the list goes on with what was loaded, which goOn adds below. */
  const goesOn = loaded.goesOn && kept.data !== data;
  const list = kept.data === data || goesOn ? kept : listOf(data);
  // What marking has led to, until the page is loaded again.
  const [result, setResult] = useState({ data, failure: "", news: "" });
  const { failure, news } =
    result.data === data ? result : { failure: "", news: "" };
  const holdStill = useStill();
  const scroller = useScroller();
  const newest = useRef<HTMLDivElement>(null);

  // The list with all changes, also those that do not show yet.
  const latest = useRef(list);
  useEffect(() => {
    latest.current = list;
  });
  const { above, addAbove, clearAbove } = useAbove(newest);
  /** Adds what came by itself, unless there is no room. */
  function addNew(edit: (list: NotificationList) => NotificationList) {
    const last = latest.current;
    if (last.data !== data) return true; // That page is gone.
    const next = edit(last);
    if (next.newest === last.newest) return true;
    if (next.items.length > maxItems) return false;
    holdStill();
    latest.current = next;
    setKept(next);
    if (!isFollowing(scroller.current)) {
      addAbove(Math.max(next.items.length - last.items.length, 0));
    }
    return true;
  }
  const lacksSome = useRef(false);
  const live = useNewest<Notification>({
    on: data.first && !isAsking,
    streams: current?.can.live === true,
    timeline: null,
    data,
    lacksSome: () => lacksSome.current,
    pick: ({ notification }) => notification,
    idOf: ({ id }) => id,
    async loadNewer() {
      const asked = latest.current.newest;
      if (current === null) return "all";
      const query = asked === null ? "" : `?since=${encodeURIComponent(asked)}`;
      const found = await sendAs<NotificationPage>(
        current,
        "GET",
        `/notifications${query}`,
      );
      const fits = addNew((last) => ({
        ...withNewer(last, found, asked),
        unread: true,
      }));
      if (!fits) return "no room";
      return asked === null ? "all" : found.items.map(({ id }) => id);
    },
    add: (arrived) => addNew((last) => withArrived(last, arrived)),
    beforeChange: () => holdStill(),
  });
  useFollowTop(live.state);

  const { first } = data;
  const { items, older, unread } = list;
  const marksItself = first && unread && !isOld && failure === "" && !!current;

  // How many are unread now is newer than what the header knows.
  const { unread: number, followRequests, heldBack } = data.notifications;
  useEffect(() => {
    if (current && number !== null && !isOld) {
      const now = { unread: number, followRequests: followRequests === true };
      report(current.id, now, askedAt);
    }
  }, [current, number, followRequests, isOld, askedAt, report]);

  /** Goes on with what the server has now, after coming back to the page. */
  function goOn() {
    const now = listOf(data);
    const isTop = isAtTop(scroller.current);
    const { anchor } = currentPosition(scroller.current);
    // Similar ones may be grouped in another way now, so that the two cannot be
    // joined. Whoever reads further down keeps the list and gets what follows it.
    const isThere = isTop || now.items.some(({ id }) => id === anchor);
    lacksSome.current = !isThere;
    if (isThere && !isTop) {
      const known = new Set(kept.items.map(({ id }) => id));
      holdStill();
      addAbove(
        Math.max(
          now.items.findIndex(({ id }) => known.has(id)),
          0,
        ),
      );
    }
    latest.current = isThere ? now : { ...kept, data, unread: now.unread };
    setKept(latest.current);
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each page
  useLayoutEffect(() => {
    if (goesOn) {
      goOn();
      return;
    }
    lacksSome.current = false;
    if (kept.data !== data) {
      setKept(listOf(data));
      clearAbove();
    }
  }, [data]);

  /** Marks them, unless there are newer ones, which are shown then. */
  async function mark() {
    if (current === null) return;
    const seen = list.newest;
    const { marked, newer, unchecked } = await sendAs<ReadMark>(
      current,
      "POST",
      `/notifications/read`,
      { seen: seen ?? "" },
    );
    const arrived = newer.items.length;
    if (marked) report(current.id, { unread: 0 });
    if (arrived > 0) holdStill();
    setResult({
      data,
      failure: "",
      news:
        arrived > 0 && !isFollowing(scroller.current)
          ? "There are newer notifications above."
          : unchecked
            ? "They are marked as read. New ones may have arrived meanwhile."
            : "",
    });
    setKept((last) => {
      // The page has been loaded again since, and knows better.
      if (last.data !== data) return last;
      const now = withNewer(last, newer, seen);
      // Others may have arrived since the answer was made.
      const others = now.newest !== (newer.newest ?? seen);
      return { ...now, unread: !marked || arrived > 0 || others };
    });
  }
  const markNow = useRef(mark);
  useEffect(() => {
    markNow.current = mark;
  });

  // Each time others are the newest, they have to be seen first.
  // biome-ignore lint/correctness/useExhaustiveDependencies: see above
  useEffect(() => {
    if (!marksItself || newest.current === null) return;
    const seen = () => {
      markNow.current().catch((error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (error.code === "not_logged_in") leave(location.href);
        else setResult({ data, failure: error.message, news: "" });
      });
    };
    return whenSeen(newest.current, seen, scroller.current);
  }, [marksItself, list.newest, data]);

  async function load(asked: string) {
    if (current === null) return;
    const found = await sendAs<NotificationPage>(
      current,
      "GET",
      `/notifications?until=${encodeURIComponent(asked)}`,
    );
    setKept((last) => withOlder(last, found, asked));
  }

  const next = older && `${href}?until=${encodeURIComponent(older)}`;
  return (
    <>
      <PageHead
        heading={<h1>Notifications</h1>}
        live={live.state === "live"}
        what="ones"
      >
        <Refresh href={first ? href : ""}>Look for new ones</Refresh>
      </PageHead>
      <div className="pager">
        {!first && (
          <Link className="button" href={href} anew>
            <ArrowUp />
            Go to the newest
          </Link>
        )}
        {first && unread && !marksItself && !isAsking && (
          <ActionButton action={mark}>
            <CheckCheck />
            Mark as read
          </ActionButton>
        )}
        <span role="status" className="muted">
          {news}
        </span>
      </div>
      {/* Small screens have no room for it in the navigation. */}
      {current !== null && counts[current.id]?.followRequests && (
        <div className="notice with-sign narrow-only">
          <UserRoundPlus />
          <div>
            <p>Somebody asks to follow this account.</p>
            <Link className="button" href={`${base}/follow-requests`}>
              <UserRoundCheck />
              Answer follow requests
            </Link>
          </div>
        </div>
      )}
      {live.state === "behind" && (
        <p className="notice">
          There are more new notifications than mikao adds by itself, so none
          are added now.
        </p>
      )}
      <NewAbove above={above} what="new notification" />
      {failure && (
        <p className="problem" role="alert">
          Marking these as read: {failure}
        </p>
      )}
      {first && heldBack && <Held held={heldBack} />}
      <div ref={newest} />
      {items.length === 0 ? (
        <div className="nothing">
          <Bell />
          <p>
            {first && older === null
              ? "There are no notifications yet."
              : "There are no notifications in this part."}
          </p>
        </div>
      ) : (
        <ol className="notes">
          {items.map((item) => (
            <li key={item.id} data-anchor={item.id}>
              <NotificationItem about={item} />
            </li>
          ))}
        </ol>
      )}
      <div className="pager">
        {older !== null && next !== null ? (
          items.length < maxItems ? (
            <LoadLink href={next} load={() => load(older)}>
              <ChevronDown />
              Show older ones
            </LoadLink>
          ) : (
            <Link className="button" href={next}>
              <ChevronDown />
              Show older ones
            </Link>
          )
        ) : (
          items.length > 0 && (
            <span className="muted">There are no older ones.</span>
          )
        )}
      </div>
    </>
  );
}

/** Leads to what the server keeps out of the list, if anything. */
function Held({ held }: { held: HeldBack }) {
  const says = saysHeldBack(held);
  if (says === "") return null;
  const page = webUrl(held.url);
  return (
    <div className="notice with-sign">
      <Filter />
      <div>
        <p>{says}</p>
        {page && (
          <External className="button" url={page}>
            <ExternalLink />
            Look at them on {page.host}
          </External>
        )}
      </div>
    </div>
  );
}
