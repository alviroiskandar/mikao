import { useState } from "react";

import { Link } from "../Link";
import { useAccountPages } from "../notes/account";
import { Composer, labelOf } from "../notes/Composer";
import { Note } from "../notes/Note";
import type {
  Composer as ComposerData,
  Compose as Data,
  Posted,
} from "../pagedata.gen";

export const titleOfComposer = ({ target }: ComposerData) => labelOf(target);

/** The page for writing a note, a reply or a quote. */
export function Compose({ data: { composer } }: { data: Data }) {
  const pages = useAccountPages();
  const [posted, setPosted] = useState<Posted | null>(null);
  const { target } = composer;
  return (
    <>
      <h1>{titleOfComposer(composer)}</h1>
      {target && <Note note={target.note} />}
      <div role="status">
        {posted && (
          <p className="notice">
            Posted as {posted.account}.{" "}
            <Link href={pages.note(posted.id)}>Show it</Link>
          </p>
        )}
      </div>
      <Composer composer={composer} posted={setPosted} />
    </>
  );
}
