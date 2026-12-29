import { X } from "lucide-react";
import { useEffect, useState } from "react";

import { accountApi, useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { Problem } from "../Form";
import type {
  Composer as ComposerData,
  Posted,
  ScheduledPost,
} from "../pagedata.gen";
import { Composer } from "./Composer";

interface Props {
  noteId: string;
  quote: boolean;
  posted: (posted: Posted) => void;
  scheduled: (post: ScheduledPost) => void;
  close: () => void;
}

/**
 * A composer for a reply or a quote below the note. It asks for the note
 * again, so that its visibility is the current one.
 */
export function ComposeHere({
  noteId,
  quote,
  posted,
  scheduled,
  close,
}: Props) {
  const { current } = useAccounts();
  const [composer, setComposer] = useState<ComposerData | null>(null);
  const [error, setError] = useState("");
  const source =
    current &&
    `${accountApi(current)}/composer?${quote ? "quote" : "reply"}=${encodeURIComponent(noteId)}`;

  useEffect(() => {
    if (source === null) return;
    let gone = false;
    send<ComposerData>("GET", source).then(
      (found) => gone || setComposer(found),
      (caught) => {
        if (gone) return;
        setError(
          caught instanceof ApiError ? caught.message : "That did not work.",
        );
      },
    );
    return () => {
      gone = true;
    };
  }, [source]);

  return (
    <div className="composer-place">
      {composer && (
        <Composer
          composer={composer}
          posted={posted}
          scheduled={scheduled}
          close={close}
        />
      )}
      {composer === null && !error && <p role="status">Loading...</p>}
      {error && (
        <>
          <Problem text={error} />
          <button type="button" onClick={close}>
            <X />
            Close
          </button>
        </>
      )}
    </div>
  );
}
