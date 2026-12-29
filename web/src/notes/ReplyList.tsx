import { useLayoutEffect } from "react";

import { useAccounts } from "../accounts";
import { sendAs } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link } from "../Link";
import { useLoaded } from "../loaded";
import type { Note as NoteData, Replies } from "../pagedata.gen";
import { isAtTop, useScroller } from "../position";
import { useStill } from "../useStill";
import { useAccountPages } from "./account";
import { NoteItem } from "./NoteItem";

/** Replies nested deeper are on the page of the note they reply to. */
const maxDepth = 4;

interface Props {
  /** The note whose replies these are. */
  to: NoteData;
  /** Those that came with the page, or null if they were not loaded. */
  given: Replies | null;
  /** How many replies are around these. */
  depth: number;
}

/** The replies to a note, with those to them inside. */
export function ReplyList({ to, given, depth }: Props) {
  const { current } = useAccounts();
  const page = useAccountPages().note(to.id);
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept(`replies to ${to.id}`, {
    given,
    replies: given,
  });
  const { goesOn } = useLoaded();
  const replies = kept.given === given || goesOn ? kept.replies : given;
  const holdStill = useStill();
  const scroller = useScroller();
  // biome-ignore lint/correctness/useExhaustiveDependencies: once for each page
  useLayoutEffect(() => {
    if (kept.given === given) return;
    if (goesOn && !isAtTop(scroller.current)) holdStill();
    setKept({
      given,
      replies: goesOn ? renewed(kept.replies, given) : given,
    });
  }, [given]);

  /** Loads the first ones, or those after a place. */
  async function load(asked: string | null) {
    if (current === null) return;
    const path = `/notes/${encodeURIComponent(to.id)}`;
    const found = await sendAs<Replies>(
      current,
      "GET",
      `${path}/replies${afterOf(asked)}`,
    );
    setKept((last) => {
      if ((last.replies?.next ?? null) !== asked) return last;
      const items = last.replies?.items ?? [];
      const known = new Set(items.map(({ note }) => note.id));
      const fresh = found.items.filter(({ note }) => !known.has(note.id));
      return {
        ...last,
        replies: { items: [...items, ...fresh], next: found.next },
      };
    });
  }

  if (replies === null) {
    if (to.repliesCount === 0) return null;
    const label =
      to.repliesCount === 1
        ? "Show 1 reply"
        : `Show ${to.repliesCount} replies`;
    return (
      <p>
        {depth < maxDepth ? (
          <LoadLink href={page} load={() => load(null)}>
            {label}
          </LoadLink>
        ) : (
          <Link href={page}>{label}</Link>
        )}
      </p>
    );
  }
  const { next } = replies;
  return (
    <>
      {replies.items.length > 0 && (
        <ol className={depth === 0 ? "notes" : "notes nested"}>
          {replies.items.map((reply) => (
            <li key={reply.note.id}>
              <div data-anchor={reply.note.id}>
                <NoteItem
                  note={reply.note}
                  // Of a reply to something that is not to be seen here.
                  withReply={
                    reply.note.content !== undefined &&
                    reply.note.reply?.id !== to.id
                  }
                />
              </div>
              <ReplyList
                to={reply.note}
                given={reply.replies}
                depth={depth + 1}
              />
            </li>
          ))}
        </ol>
      )}
      {replies.items.length === 0 && (depth === 0 || to.repliesCount > 0) && (
        <p className="muted">There are no replies that this account sees.</p>
      )}
      {next !== null && (
        <p>
          <LoadLink href={page + afterOf(next)} load={() => load(next)}>
            Show more replies
          </LoadLink>
        </p>
      )}
    </>
  );
}

const afterOf = (id: string | null) =>
  id === null ? "" : `?after=${encodeURIComponent(id)}`;

/** Has the first replies as they are now, and after them those loaded since. */
function renewed(last: Replies | null, given: Replies | null): Replies | null {
  if (last === null || given === null) return given ?? last;
  const known = new Set(given.items.map(({ note }) => note.id));
  const end = last.items.findLastIndex(({ note }) => known.has(note.id));
  const rest = last.items.slice(end + 1);
  return end < 0 || given.next === null || rest.length === 0
    ? given
    : { items: [...given.items, ...rest], next: last.next };
}
