import { ArrowUp, SmilePlus } from "lucide-react";
import { useEffect, useState } from "react";

import { useAccounts } from "../accounts";
import { listenToAll } from "../happened";
import { Link, useNavigate } from "../Link";
import { PageHead, Refresh } from "../live/PageHead";
import { useAccountPages } from "../notes/account";
import { useChanged } from "../notes/changes";
import { NoteItem } from "../notes/NoteItem";
import { ReactionEmoji } from "../notes/Reactions";
import type { NoteReactions as Data, Note } from "../pagedata.gen";
import { More, usePaged } from "../users/paged";
import { UserItem } from "../users/UserItem";
import { useWords } from "../words";

/** Who reacted to a note, with one of its reactions or with any. */
export function NoteReactions({ data }: { data: Data }) {
  const { note, reaction, users, first } = data;
  const pages = useAccountPages();
  const words = useWords();
  const now = useChanged(note) ?? note;
  const query = reaction && `?reaction=${encodeURIComponent(reaction)}`;
  const path = `/notes/${encodeURIComponent(note.id)}/reactions${query}`;
  const { list, load } = usePaged(users, path, { keyOf: ({ id }) => id });
  useOwnChange(note);
  // As the note was when the server said who, and not as it is by now.
  const count = note.reactions
    .filter((one) => reaction === "" || one.reaction === reaction)
    .reduce((sum, { count }) => sum + count, 0);
  const urls = new Map(now.reactions.map((one) => [one.reaction, one.url]));
  const isShort =
    first && list.next === null && list.items.length < count && !note.hidden;
  return (
    <>
      <PageHead heading={<h1>{words.Reactions}</h1>}>
        <Refresh />
      </PageHead>
      <div className="thread-note" data-anchor={`note ${note.id}`}>
        <NoteItem note={note} />
      </div>
      {words.reactionsDiffer && now.reactions.length > 0 && (
        <Kinds note={now} shown={reaction} />
      )}
      {!first && (
        <p>
          <Link
            className="button"
            href={pages.reactions(note.id, reaction)}
            anew
          >
            <ArrowUp />
            Go to the latest
          </Link>
        </p>
      )}
      {list.items.length === 0 ? (
        <div className="nothing">
          <SmilePlus />
          <p>
            {isShort
              ? "The server does not say who they are."
              : `There is nobody${first ? " yet" : " in this part"}.`}
          </p>
        </div>
      ) : (
        <ul className="notes">
          {list.items.map(({ id, user, reaction: given }) => (
            <li key={id} data-anchor={id}>
              <UserItem user={user}>
                {words.reactionsDiffer && !reaction && (
                  <span className="reacted">
                    <ReactionEmoji
                      reaction={given}
                      url={urls.get(given) ?? ""}
                    />
                  </span>
                )}
              </UserItem>
            </li>
          ))}
        </ul>
      )}
      <More list={list} load={load} path={path} />
      {isShort && list.items.length > 0 && (
        <p className="muted">The server does not name everybody it counts.</p>
      )}
    </>
  );
}

/** Loads the list again once the account has changed its own reaction. */
function useOwnChange({ id }: Note) {
  const { current } = useAccounts();
  const { reload, refresh } = useNavigate();
  useEffect(
    () =>
      listenToAll((happened) => {
        if (
          happened.what === "changed" &&
          happened.accountId === current?.id &&
          happened.path === `/notes/${encodeURIComponent(id)}/reaction`
        ) {
          if (refresh) refresh().catch(() => {});
          else reload();
        }
      }),
    [id, current?.id, reload, refresh],
  );
}

/** A note can have thousands. */
const maxKinds = 40;

interface KindsProps {
  note: Note;
  /** The one whose users show, or empty for all. */
  shown: string;
}

/** Leads to those with each reaction. */
function Kinds({ note, shown }: KindsProps) {
  const [all, setAll] = useState(false);
  const pages = useAccountPages();
  const { reactions } = note;
  const some = all
    ? reactions
    : reactions.filter(
        ({ reaction }, index) => index < maxKinds || reaction === shown,
      );
  const rest = reactions.length - some.length;
  const sum = reactions.reduce((sum, { count }) => sum + count, 0);
  return (
    <nav className="kinds" aria-label="Kinds of reactions">
      <Link
        href={pages.reactions(note.id)}
        aria-current={shown === "" ? "page" : undefined}
      >
        All {sum}
      </Link>
      {some.map(({ reaction, url, count }) => (
        <Link
          key={reaction}
          href={pages.reactions(note.id, reaction)}
          aria-current={reaction === shown ? "page" : undefined}
        >
          <ReactionEmoji reaction={reaction} url={url} /> {count}
        </Link>
      ))}
      {rest > 0 && (
        <button type="button" onClick={() => setAll(true)}>
          {rest} more
        </button>
      )}
    </nav>
  );
}
