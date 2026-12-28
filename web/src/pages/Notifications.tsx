import { useContext, useEffect, useRef, useState } from "react";

import { accountApi, useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton, LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link, useNavigate } from "../Link";
import { AccountPath } from "../notes/account";
import { listOf, withNewer, withOlder } from "../notifications/list";
import { NotificationItem } from "../notifications/NotificationItem";
import { whenSeen } from "../notifications/seen";
import type {
  Notifications as Data,
  NotificationPage,
  ReadMark,
} from "../pagedata.gen";
import { useUnread } from "../unread";
import { useStill } from "../useStill";

/** Beyond this, older ones are on a page of their own. */
const maxItems = 200;

/**
 * The notifications of an account. The reader has seen them when the
 * newest one was on the screen for a moment; then, and not before, they
 * are marked as read. docs/design/06-web.md
 */
export function Notifications({ data }: { data: Data }) {
  const { current } = useAccounts();
  const { reload, leave } = useNavigate();
  const { report } = useUnread();
  const href = `${useContext(AccountPath)}/notifications`;
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("notifications", listOf(data));
  const list = kept.data === data ? kept : listOf(data);
  // What one comes back to is as old as when one left it, so it does not
  // tell what is the newest now.
  const [shown, setShown] = useKept<Data | null>("shown before", null);
  const [cameBackTo] = useState(shown);
  useEffect(() => setShown(data), [data, setShown]);
  // What marking has led to, until the page is loaded again.
  const [result, setResult] = useState({ data, failure: "", news: "" });
  const { failure, news } =
    result.data === data ? result : { failure: "", news: "" };
  const holdStill = useStill();
  const newest = useRef<HTMLDivElement>(null);

  const { first } = data;
  const { items, older, unread } = list;
  const marksItself =
    first && unread && cameBackTo !== data && failure === "" && !!current;

  // How many are unread now is newer than what the header knows.
  const { unread: number, followRequests } = data.notifications;
  useEffect(() => {
    if (current && number !== null && cameBackTo !== data) {
      report(current.id, {
        unread: number,
        followRequests: followRequests === true,
      });
    }
  }, [current, number, followRequests, cameBackTo, data, report]);

  /** Marks them, unless there are newer ones, which are shown then. */
  async function mark() {
    if (current === null) return;
    const { marked, newer, unchecked } = await send<ReadMark>(
      "POST",
      `${accountApi(current)}/notifications/read`,
      { seen: list.newest ?? "" },
    );
    const arrived = newer.items.length;
    if (marked) report(current.id, { unread: 0 });
    if (arrived > 0) holdStill();
    setResult({
      data,
      failure: "",
      news:
        arrived > 0
          ? "There are newer notifications above."
          : unchecked
            ? "They are marked as read. New ones may have arrived meanwhile."
            : "",
    });
    setKept((last) => {
      const now = last.data === data ? last : list;
      return { ...withNewer(now, newer), unread: !marked || arrived > 0 };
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
    return whenSeen(newest.current, () => {
      markNow.current().catch((error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (error.code === "not_logged_in") leave(location.href);
        else setResult({ data, failure: error.message, news: "" });
      });
    });
  }, [marksItself, list.newest, data]);

  async function load(asked: string) {
    if (current === null) return;
    const found = await send<NotificationPage>(
      "GET",
      `${accountApi(current)}/notifications?until=${encodeURIComponent(asked)}`,
    );
    setKept((last) =>
      withOlder(last.data === data ? last : list, found, asked),
    );
  }

  const next = older && `${href}?until=${encodeURIComponent(older)}`;
  return (
    <>
      <h1>Notifications</h1>
      <div className="pager">
        {first ? (
          <Link href={href} follow={reload}>
            Look for new ones
          </Link>
        ) : (
          <Link href={href}>Go to the newest</Link>
        )}
        {first && unread && !marksItself && (
          <ActionButton action={mark}>Mark as read</ActionButton>
        )}
        <span role="status" className="muted">
          {news}
        </span>
      </div>
      {failure && (
        <p className="problem" role="alert">
          Marking these as read: {failure}
        </p>
      )}
      <div ref={newest} />
      {items.length === 0 ? (
        <p>
          {first && older === null
            ? "There are no notifications yet."
            : "There are no notifications in this part."}
        </p>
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
              Show older ones
            </LoadLink>
          ) : (
            <Link href={next}>Show older ones</Link>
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
