import { useState } from "react";

import { ConfirmButton } from "../Form";
import type { Note, Poll as PollData } from "../pagedata.gen";
import { Time } from "../Time";
import { useNow } from "../useNow";
import { PlainMfm } from "./Mfm";
import { useNoteWrites } from "./writes";

interface Props {
  poll: PollData;
  emojis: Record<string, string>;
  /** Votes for the choice with this index, as the account that is named. */
  vote?: { as: string; send: (choice: number) => Promise<void> };
}

/** A poll in which the account of the page can vote. */
export function OpenPoll({ note, poll }: { note: Note; poll: PollData }) {
  const writes = useNoteWrites(note);
  return (
    <Poll
      poll={poll}
      emojis={note.emojis}
      {...(writes && {
        vote: { as: writes.account.address, send: writes.vote },
      })}
    />
  );
}

/** As many as Misskey allows; other servers may send more. */
const maxChoices = 10;

/** The state of a poll. */
export function Poll({ poll, emojis, vote }: Props) {
  const [all, setAll] = useState(false);
  const now = useNow();
  const total = poll.choices.reduce((sum, { votes }) => sum + votes, 0);
  const end = poll.expiresAt;
  const ended = end !== null && now !== null && Date.parse(end) <= now;
  const open =
    !ended && (poll.multiple || !poll.choices.some(({ mine }) => mine));
  return (
    <div className="poll">
      <ul>
        {(all ? poll.choices : poll.choices.slice(0, maxChoices)).map(
          ({ text, votes, mine }, index) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: votes name choices by index
            <li key={index}>
              <span className="poll-choice">
                <PlainMfm text={text} emojis={emojis} />
                {mine && <strong> (your vote)</strong>}
              </span>{" "}
              <span className="muted">
                {count(votes, "vote")},{" "}
                {total && Math.round((votes / total) * 100)}%
              </span>
              {vote && open && !mine && (
                <ConfirmButton
                  label="Vote"
                  title={`Vote for ${text}`}
                  question={`Vote as ${vote.as}?`}
                  action={() => vote.send(index)}
                >
                  <p>
                    You choose <bdi>{text}</bdi>. A vote cannot be taken back.
                  </p>
                </ConfirmButton>
              )}
              <progress aria-hidden="true" max={total || 1} value={votes} />
            </li>
          ),
        )}
      </ul>
      {!all && poll.choices.length > maxChoices && (
        <button type="button" onClick={() => setAll(true)}>
          {count(poll.choices.length - maxChoices, "more choice")}
        </button>
      )}
      <p className="muted">
        {count(total, "vote")}
        {poll.multiple && " - several choices allowed"}
        {end !== null && (
          <>
            {ended ? " - ended " : " - end: "}
            <Time value={end} />
          </>
        )}
      </p>
    </div>
  );
}

export const count = (n: number, unit: string) =>
  `${n} ${unit}${n === 1 ? "" : "s"}`;
