import { Check } from "lucide-react";
import { useState } from "react";

import { ConfirmButton, useReady } from "../Form";
import type { Note, Poll as PollData } from "../pagedata.gen";
import { Time } from "../Time";
import { useNow } from "../useNow";
import { PlainMfm } from "./Mfm";
import { useNoteWrites } from "./writes";

interface Props {
  poll: PollData;
  emojis: Record<string, string>;
  /**
   * Votes for the choices with these indexes, as the account that is named:
   * once for all of them if together is true, and otherwise for one at a time.
   */
  vote?: {
    as: string;
    together: boolean;
    send: (...chosen: number[]) => Promise<void>;
  };
}

/** A poll in which the account of the page can vote. */
export function OpenPoll({ note, poll }: { note: Note; poll: PollData }) {
  const writes = useNoteWrites(note);
  return (
    <Poll
      poll={poll}
      emojis={note.emojis}
      {...(writes && {
        vote: {
          as: writes.account.address,
          together: writes.account.can.votesTogether,
          send: writes.vote,
        },
      })}
    />
  );
}

/** As many as Misskey allows; other servers may send more. */
const maxChoices = 10;

/** The state of a poll. */
export function Poll({ poll, emojis, vote }: Props) {
  const [all, setAll] = useState(false);
  const [chosen, setChosen] = useState<number[]>([]);
  const ready = useReady();
  const now = useNow();
  const total = poll.choices.reduce((sum, { votes }) => sum + votes, 0);
  // Where several choices are allowed, the parts are those of the voters.
  const { voters = null, votesHidden = false } = poll;
  const whole = voters !== null && poll.multiple ? voters : total;
  const end = poll.expiresAt;
  const ended = end !== null && now !== null && Date.parse(end) <= now;
  const several = poll.multiple && vote?.together === true;
  const open =
    !ended &&
    !poll.closed &&
    ((poll.multiple && !several) || !poll.choices.some(({ mine }) => mine));
  const toggle = (index: number, on: boolean) =>
    setChosen((last) =>
      on
        ? [...last, index].sort((a, b) => a - b)
        : last.filter((i) => i !== index),
    );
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
              {vote && open && several && (
                <label className="switch">
                  <input
                    type="checkbox"
                    aria-label={`Choose ${text}`}
                    disabled={!ready}
                    checked={chosen.includes(index)}
                    onChange={(event) => toggle(index, event.target.checked)}
                  />
                </label>
              )}
              {vote && open && !several && !mine && (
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
      {vote && open && several && chosen.length > 0 && (
        <ConfirmButton
          label="Vote"
          icon={<Check />}
          question={`Vote as ${vote.as}?`}
          action={() => vote.send(...chosen)}
        >
          <p>You choose:</p>
          <ul>
            {chosen.map((index) => (
              <li key={index}>
                <bdi>{poll.choices[index]?.text}</bdi>
              </li>
            ))}
          </ul>
          <p>A vote cannot be taken back, and you can vote only once.</p>
        </ConfirmButton>
      )}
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
