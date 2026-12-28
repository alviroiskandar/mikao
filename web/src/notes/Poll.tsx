import { useState } from "react";

import type { Poll as PollData } from "../pagedata.gen";
import { Time } from "../Time";
import { useNow } from "../useNow";
import { PlainMfm } from "./Mfm";

interface Props {
  poll: PollData;
  emojis: Record<string, string>;
}

/** As many as Misskey allows; other servers may send more. */
const maxChoices = 10;

/** The state of a poll. */
export function Poll({ poll, emojis }: Props) {
  const [all, setAll] = useState(false);
  const now = useNow();
  const total = poll.choices.reduce((sum, { votes }) => sum + votes, 0);
  const end = poll.expiresAt;
  const ended = end !== null && now !== null && Date.parse(end) <= now;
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
