import { Link } from "../Link";
import { useAccountPages } from "../notes/account";
import { NoteItem } from "../notes/NoteItem";
import { count } from "../notes/Poll";
import { ReplyList } from "../notes/ReplyList";
import type { NoteThread as Data, Note as NoteData } from "../pagedata.gen";

/** How many of the notes that the note replies to show without asking. */
const maxBefore = 3;

export function NoteThread({ data: { thread, first } }: { data: Data }) {
  const { note, ancestors, replies } = thread;
  const pages = useAccountPages();
  const far = ancestors.slice(0, -maxBefore);
  return (
    <>
      <h1>Note</h1>
      {far.length > 0 && (
        <details>
          <summary>Show {count(far.length, "earlier note")}</summary>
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
      <h2>Replies</h2>
      {!first && (
        <p>
          <Link href={pages.note(note.id)}>Show the first replies</Link>
        </p>
      )}
      <ReplyList to={note} given={replies} depth={0} />
    </>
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
