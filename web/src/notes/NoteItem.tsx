import type { ComponentProps } from "react";

import { useChanged, useWatched } from "./changes";
import { Note } from "./Note";
import { NoteActions } from "./NoteActions";

/**
 * A note on a page, as it is now and with what one can do with it.
 * Whatever shows notes of an account uses this and not Note.
 */
export function NoteItem({
  note,
  ...props
}: Omit<ComponentProps<typeof Note>, "actions">) {
  const now = useChanged(note);
  useWatched(note);
  if (now === null) return <p className="note-context">It was deleted.</p>;
  return (
    <Note
      {...props}
      note={now}
      actions={(original, renote) => (
        <NoteActions note={original} renote={renote} />
      )}
    />
  );
}
