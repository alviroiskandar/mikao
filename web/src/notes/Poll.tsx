import { Check } from "lucide-react";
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
  // Where several choices are allowed, the parts are those of the voters.
  const { voters = null, votesHidden = false } = poll;
  const whole = voters !== null && poll.multiple ? voters : total;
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
              <span className="poll-text">
                <span className="poll-choice">
                  <PlainMfm text={text} emojis={emojis} />
                  {mine && <strong> (your vote)</strong>}
                </span>{" "}
                {!votesHidden && (
                  <span className="muted">
                    {count(votes, "vote")},{" "}
                    {whole && Math.min(Math.round((votes / whole) * 100), 100)}%
                  </span>
                )}
              </span>
              {vote && open && !mine && (
                <ConfirmButton
                  label="Vote"
                  icon={<Check />}
                  title={`Vote for ${text}`}
                  question={`Vote as ${vote.as}?`}
                  action={() => vote.send(index)}
                >
                  <p>
                    You choose <bdi>{text}</bdi>. A vote cannot be taken back.
                  </p>
                </ConfirmButton>
              )}
              {!votesHidden && (
                <progress aria-hidden="true" max={whole || 1} value={votes} />
              )}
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
        {votesHidden ? "The votes show at the end" : count(total, "vote")}
        {voters !== null && poll.multiple && ` of ${count(voters, "user")}`}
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
