import { ArrowLeft } from "lucide-react";
import { useEffect, useState } from "react";

import { Link, useNavigate } from "../Link";
import { useAccountPages } from "../notes/account";
import { Composer } from "../notes/Composer";
import { Note } from "../notes/Note";
import type { EditScheduled as Data, ScheduledState } from "../pagedata.gen";
import "../scheduled/scheduled.css";
import { useWords } from "../words";

/** Why a post cannot be changed. */
const reasons: Record<ScheduledState, string> = {
  pending: "",
  failed: "",
  sending: "It is too late: it is being sent at this moment.",
  posted: "It is too late: it was posted already.",
  unknown: "It may have been posted or not, so decide about that first.",
  cancelled: "It was cancelled.",
};

/** The page for changing a scheduled post. */
export function EditScheduled({ data }: { data: Data }) {
  const pages = useAccountPages();
  const { navigate } = useNavigate();
  const { post, composer, gone, all } = data;
  const { note } = useWords();
  const [saved, setSaved] = useState(false);
  // Once the composer has nothing unsent any more, or it would ask.
  // biome-ignore lint/correctness/useExhaustiveDependencies: once it is saved
  useEffect(() => {
    if (saved) navigate(pages.scheduled);
  }, [saved]);
  return (
    <>
      <h1>
        {all ? "Change posts of several accounts" : "Change a scheduled post"}
      </h1>
      {composer?.target && <Note note={composer.target.note} />}
      {post.problem && <p className="problem">{post.problem.message}</p>}
      {gone && (
        <p className="notice">
          The {note} that this replies to or quotes cannot be read any more. If
          you save, this becomes a {note} of its own.
        </p>
      )}
      {composer ? (
        <Composer
          // Another version starts anew.
          key={post.version}
          composer={composer}
          edited={post}
          editsAll={all}
          posted={() => {}}
          scheduled={() => setSaved(true)}
        />
      ) : (
        <p>{reasons[post.state]}</p>
      )}
      <p>
        <Link className="button" href={pages.scheduled}>
          <ArrowLeft />
          Back to the scheduled posts
        </Link>
      </p>
    </>
  );
}
