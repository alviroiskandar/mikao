import { ChartColumn, Plus } from "lucide-react";
import type { Composer } from "../pagedata.gen";
import type { DraftPoll } from "./draft";

const minute = 60;
const hour = 60 * minute;
const day = 24 * hour;
const durations: [number, string][] = [
  [0, "It has no end"],
  [hour, "1 hour"],
  [6 * hour, "6 hours"],
  [day, "1 day"],
  [3 * day, "3 days"],
  [7 * day, "7 days"],
  [30 * day, "30 days"],
];

type Limits = Pick<
  Composer,
  "maxChoices" | "choiceLimit" | "pollsEnd" | "minOpenFor" | "maxOpenFor"
>;

/** How long a poll can be open on the server. */
function durationsOf({ pollsEnd, minOpenFor, maxOpenFor }: Limits) {
  if (!pollsEnd) return durations;
  return [
    [5 * minute, "5 minutes"] as const,
    [30 * minute, "30 minutes"] as const,
    ...durations,
  ].filter(
    ([seconds]) =>
      seconds > 0 &&
      seconds >= minOpenFor &&
      (maxOpenFor === 0 || seconds <= maxOpenFor),
  );
}

export const newPoll = ({ pollsEnd }: Limits): DraftPoll => ({
  choices: ["", ""],
  multiple: false,
  openFor: pollsEnd ? day : 0,
});

interface Props {
  poll: DraftPoll;
  limits: Limits;
  change: (poll: DraftPoll) => void;
}

/** Writes a poll. Empty choices are left out. */
export function PollFields({ poll, limits, change }: Props) {
  const { choices, multiple, openFor } = poll;
  return (
    <fieldset className="attachment">
      <legend className="box-title">
        <ChartColumn />
        Poll
      </legend>
      {choices.map((choice, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: they are only added at the end
        <label key={index} className="field">
          <span>Choice {index + 1}</span>
          <input
            type="text"
            value={choice}
            maxLength={limits.choiceLimit}
            autoComplete="off"
            required={index < 2}
            onChange={(event) =>
              change({
                ...poll,
                choices: choices.with(index, event.target.value),
              })
            }
          />
        </label>
      ))}
      <div className="actions">
        {choices.length < limits.maxChoices && (
          <button
            type="button"
            onClick={() => change({ ...poll, choices: [...choices, ""] })}
          >
            <Plus />
            Add a choice
          </button>
        )}
        <label className="switch">
          <input
            type="checkbox"
            checked={multiple}
            onChange={(event) =>
              change({ ...poll, multiple: event.target.checked })
            }
          />
          Several choices allowed
        </label>
        <label className="field">
          <span>Open for</span>
          <select
            value={openFor}
            onChange={(event) =>
              change({ ...poll, openFor: Number(event.target.value) })
            }
          >
            {durationsOf(limits).map(([seconds, label]) => (
              <option key={seconds} value={seconds}>
                {label}
              </option>
            ))}
          </select>
        </label>
      </div>
    </fieldset>
  );
}
