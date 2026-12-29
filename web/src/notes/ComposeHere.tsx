import { X } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import { Problem } from "../Form";
import type {
  Composer as ComposerData,
  Posted,
  ScheduledPost,
} from "../pagedata.gen";
import { Composer, type ComposerState } from "./Composer";
import { Note } from "./Note";
import { Overlay } from "./Overlay";

interface Props {
  noteId: string;
  quote: boolean;
  posted: (posted: Posted) => void;
  scheduled: (post: ScheduledPost) => void;
  /** Gets whether something that was not sent is kept as a draft. */
  close: (kept: boolean) => void;
}

/**
 * A composer for a reply or a quote, over the page, with the note. It asks
 * for the note again, so that its visibility is the current one.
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
  const source = `/composer?${quote ? "quote" : "reply"}=${encodeURIComponent(noteId)}`;

  useEffect(() => {
    if (current === null) return;
    let gone = false;
    sendAs<ComposerData>(current, "GET", source).then(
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
  }, [current, source]);

  const state = useRef<ComposerState>({
    busy: false,
    uploading: false,
    unsent: false,
    kept: true,
  });
  function mayClose() {
    const { busy, uploading, unsent, kept } = state.current;
    if (busy) return false;
    if (unsent && !kept) return confirm(lost);
    return !uploading || confirm(cancels);
  }
  const closed = () => close(state.current.unsent && state.current.kept);

  return (
    <Overlay
      title={quote ? "Quote" : "Reply"}
      closed={closed}
      mayClose={mayClose}
    >
      <div className="overlay-body">
        {composer?.target && (
          <div className="answered">
            <Note note={composer.target.note} withReply={false} />
          </div>
        )}
        {composer && (
          <Composer
            composer={composer}
            posted={posted}
            scheduled={scheduled}
            close={() => mayClose() && closed()}
            report={(now) => {
              state.current = now;
            }}
          />
        )}
        {composer === null && !error && <p role="status">Loading...</p>}
        {error && (
          <>
            <Problem text={error} />
            <button type="button" onClick={closed}>
              <X />
              Close
            </button>
          </>
        )}
      </div>
    </Overlay>
  );
}

const lost =
  "This browser does not keep what you wrote as a draft. Close it and lose the text?";
const cancels =
  "A file is still on its way. Close this and cancel it? What you wrote is kept as a draft.";
