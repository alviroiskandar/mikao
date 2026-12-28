import { useId } from "react";

import { chosen, offsetOf, type Schedule, timesOf, zoneName } from "./time";

interface Props {
  schedule: Schedule;
  change: (schedule: Schedule) => void;
}

/**
 * Chooses when to post. It only appears once the script runs, as the server
 * does not know the time zone.
 */
export function TimeField({ schedule, change }: Props) {
  const id = useId();
  const times = timesOf(schedule.local);
  const { at, problem } = chosen(schedule);
  return (
    <div className="field">
      <label htmlFor={`${id}time`}>Time</label>
      <input
        id={`${id}time`}
        type="datetime-local"
        value={schedule.local}
        required
        aria-invalid={problem !== null}
        aria-describedby={`${id}zone`}
        onChange={(event) =>
          change({ local: event.target.value, second: null })
        }
      />
      {times.length > 1 && (
        <fieldset className="twice">
          <legend>
            The clocks are put back then, so this time comes twice. Which one?
          </legend>
          {times.map((time, index) => (
            <label key={time.getTime()} className="switch">
              <input
                type="radio"
                name={`${id}second`}
                checked={schedule.second === (index === 1)}
                onChange={() => change({ ...schedule, second: index === 1 })}
              />
              The {index === 0 ? "first" : "second"}, {offsetOf(time)}
            </label>
          ))}
        </fieldset>
      )}
      <small
        id={`${id}zone`}
        className={problem === null ? "" : "too-long"}
        aria-live="polite"
      >
        {problem ?? `In your time zone, ${zoneName()}, ${offsetOf(at)}.`}
      </small>
    </div>
  );
}
