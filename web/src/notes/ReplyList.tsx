import { useAccounts } from "../accounts";
import { sendAs } from "../api";
import { LoadLink } from "../Form";
import { useKept } from "../kept";
import { Link } from "../Link";
import type { Note as NoteData, Replies } from "../pagedata.gen";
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
  const replies = kept.given === given ? kept.replies : given;

  async function load(after: string) {
    if (current === null) return;
    const path = `/notes/${encodeURIComponent(to.id)}`;
    const found = await sendAs<Replies>(
      current,
      "GET",
      `${path}/replies${after}`,
    );
    const known = new Set(replies?.items.map(({ note }) => note.id));
    const fresh = found.items.filter(({ note }) => !known.has(note.id));
    const items = [...(replies?.items ?? []), ...fresh];
    setKept({ given, replies: { items, next: found.next } });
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
          <LoadLink href={page} load={() => load("")}>
            {label}
          </LoadLink>
        ) : (
          <Link href={page}>{label}</Link>
        )}
      </p>
    );
  }
  const after = replies.next && `?after=${encodeURIComponent(replies.next)}`;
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
      {after && (
        <p>
          <LoadLink href={page + after} load={() => load(after)}>
            Show more replies
          </LoadLink>
        </p>
      )}
    </>
  );
}
