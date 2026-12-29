import { useState } from "react";

import { Link } from "../Link";
import { useAccountPages } from "../notes/account";
import { Composer, labelOf } from "../notes/Composer";
import { Note } from "../notes/Note";
import type {
  Composer as ComposerData,
  Compose as Data,
  Posted,
  ScheduledPost,
} from "../pagedata.gen";
import { Time } from "../Time";
import { useWords, type Vocabulary } from "../words";

export const titleOfComposer = ({ target }: ComposerData, words: Vocabulary) =>
  labelOf(target, words);

/** The page for writing a note, a reply or a quote. */
export function Compose({ data: { composer } }: { data: Data }) {
  const pages = useAccountPages();
  const [posted, setPosted] = useState<Posted | null>(null);
  const [scheduled, setScheduled] = useState<ScheduledPost | null>(null);
  const { target } = composer;
  return (
    <>
      <h1>{titleOfComposer(composer, useWords())}</h1>
      {target && <Note note={target.note} />}
      <div role="status">
        {posted && (
          <p className="notice">
            Posted as {posted.account}.{" "}
            <Link href={pages.note(posted.id)}>Show it</Link>
            {posted.warning && (
              <>
                {" "}
                <strong className="problem">{posted.warning}</strong>
              </>
            )}
          </p>
        )}
        {scheduled && (
          <p className="notice">
            Scheduled as {scheduled.account} for{" "}
            <Time value={scheduled.at} exact />.{" "}
            <Link href={pages.scheduled}>Show all scheduled posts</Link>
          </p>
        )}
      </div>
      <Composer
        composer={composer}
        posted={(posted) => {
          setPosted(posted);
          setScheduled(null);
        }}
        scheduled={(post) => {
          setScheduled(post);
          setPosted(null);
        }}
      />
    </>
  );
}
