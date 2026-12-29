import { ExternalLink, Repeat2, Reply } from "lucide-react";
import type { ReactNode } from "react";

import type { Note } from "../pagedata.gen";
import { useWords } from "../words";
import { External } from "./External";
import { webUrl } from "./url";

/** A number whose unit only shows to those who hear it; the icon tells it. */
function Count({ n, unit }: { n: number; unit: string }) {
  return (
    <span className="count">
      {n}
      <span className="visually-hidden"> {unit}</span>
    </span>
  );
}

/** How many replies a note has, or nothing if there are none. */
export function RepliesCount({ note: { repliesCount: n } }: { note: Note }) {
  if (n === 0) return null;
  return <Count n={n} unit={n === 1 ? "reply" : "replies"} />;
}

/** How many renotes a note has, or nothing if there are none. */
export function RenotesCount({ note }: { note: Note }) {
  const { renote } = useWords();
  const { renotesCount: n, renoted } = note;
  if (n === 0) return null;
  const unit = n === 1 ? renote : `${renote}s`;
  return <Count n={n} unit={renoted ? `${unit} (one is yours)` : unit} />;
}

/** Leads to a note on its own server. */
export function Original({ note }: { note: Note }) {
  const url = webUrl(note.url);
  if (url === null) return null;
  return (
    <External url={url}>
      <ExternalLink />
      <span>Open on {url.host}</span>
    </External>
  );
}

/** What there is below a note that one can only read. */
export function Counts({ note }: { note: Note }): ReactNode {
  return (
    <div className="note-actions">
      {note.repliesCount > 0 && (
        <span className="act">
          <Reply />
          <RepliesCount note={note} />
        </span>
      )}
      {note.renotesCount > 0 && (
        <span className="act">
          <Repeat2 />
          <RenotesCount note={note} />
        </span>
      )}
      <Original note={note} />
    </div>
  );
}
