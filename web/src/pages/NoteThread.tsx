import { Link } from "../Link";
import { PageHead, Refresh } from "../live/PageHead";
import { useAccountPages } from "../notes/account";
import { useChanged } from "../notes/changes";
import { External } from "../notes/External";
import { NoteItem } from "../notes/NoteItem";
import { count } from "../notes/Poll";
import { ReplyList } from "../notes/ReplyList";
import { webUrl } from "../notes/url";
import type { NoteThread as Data, Note as NoteData } from "../pagedata.gen";
import { useWords } from "../words";

/** How many of the notes that the note replies to show without asking. */
const maxBefore = 3;

export function NoteThread({ data: { thread, first } }: { data: Data }) {
  const { note, ancestors, replies } = thread;
  const pages = useAccountPages();
  const words = useWords();
  const original = webUrl(note.url);
  const far = ancestors.slice(0, -maxBefore);
  return (
    <>
      <PageHead heading={<h1>{words.Note}</h1>}>
        <Refresh />
      </PageHead>
      {far.length > 0 && (
        <details>
          <summary>Show {count(far.length, `earlier ${words.note}`)}</summary>
          <Conversation notes={far} begins />
        </details>
      )}
      <Conversation
        notes={ancestors.slice(-maxBefore)}
        begins={far.length === 0}
      />
      <div className="thread-note" data-anchor={note.id}>
        <NoteItem note={note} open withReply={ancestors.length === 0} />
      </div>
      <WhoReacted note={note} />
      <h2>Replies</h2>
      {!first && (
        <p>
          <Link href={pages.note(note.id)}>Show the first replies</Link>
        </p>
      )}
      {thread.tooLong ? (
        <p>
          This thread is too long for mikao to read it.{" "}
          {original && (
            <External url={original}>Open it on {original.host}</External>
          )}
        </p>
      ) : (
        <ReplyList to={note} given={replies} depth={0} />
      )}
    </>
  );
}

function WhoReacted({ note }: { note: NoteData }) {
  const pages = useAccountPages();
  const words = useWords();
  const now = useChanged(note);
  if (!now || now.hidden || now.reactions.length === 0) return null;
  return (
    <p>
      <Link href={pages.reactions(note.id)}>
        Who {words.reactedTo} this {words.note}
      </Link>
    </p>
  );
}

interface ConversationProps {
  /** Each replies to the one before it. */
  notes: NoteData[];
  /** Whether the first one is the first that was loaded at all. */
  begins: boolean;
}

function Conversation({ notes, begins }: ConversationProps) {
  if (notes.length === 0) return null;
  return (
    <ol className="notes">
      {notes.map((note, index) => (
        <li key={note.id} data-anchor={note.id}>
          <NoteItem note={note} withReply={begins && index === 0} />
        </li>
      ))}
    </ol>
  );
}
