/** A time as somebody chooses it, by the clocks of this browser. */
export interface Schedule {
  /** As an input of the type "datetime-local" has it, or empty. */
  local: string;
  /**
   * Which one is meant if the clocks show the time twice, when they are put
   * back: the second or the first. It is null until that is chosen.
   */
  second: boolean | null;
}

const minute = 60_000;
const day = 24 * 60 * minute;

const two = (n: number) => String(n).padStart(2, "0");

/** Writes a time for an input, by the clocks of this browser. */
export function localTime(at: Date): string {
  const date = [at.getFullYear(), two(at.getMonth() + 1), two(at.getDate())];
  return `${date.join("-")}T${two(at.getHours())}:${two(at.getMinutes())}`;
}

/** Writes the offset of a time from UTC, such as "UTC+07:00". */
export function offsetOf(at: Date): string {
  const offset = -at.getTimezoneOffset();
  const size = Math.abs(offset);
  return `UTC${offset < 0 ? "-" : "+"}${two(Math.floor(size / 60))}:${two(size % 60)}`;
}

/**
 * Returns when the clocks of this browser show a time: once as a rule,
 * never if they are put forward over it, and twice if they are put back.
 * Date alone would choose something without a word.
 */
export function timesOf(local: string): Date[] {
  const written = local.slice(0, "2026-12-31T18:00".length);
  const asUtc = Date.parse(`${written}:00Z`);
  if (Number.isNaN(asUtc)) return [];
  const found = [-day, day].map((near) => {
    const offset = new Date(asUtc + near).getTimezoneOffset();
    return asUtc + offset * minute;
  });
  return [...new Set(found)]
    .map((time) => new Date(time))
    .filter((at) => localTime(at) === written)
    .sort((a, b) => a.getTime() - b.getTime());
}

/** Returns the time that is chosen, or says what is wrong with it. */
export function chosen({
  local,
  second,
}: Schedule): { at: Date; problem: null } | { at: null; problem: string } {
  const none = (problem: string) => ({ at: null, problem });
  if (local === "") return none("Choose a date and a time.");
  const [first, other] = timesOf(local);
  if (first === undefined) {
    return none(
      "This time does not exist: the clocks are put forward over it. Choose another one.",
    );
  }
  if (other !== undefined && second === null) {
    return none("Choose which of the two times you mean.");
  }
  const at = second && other !== undefined ? other : first;
  // The minute that has begun still counts, and a bit more, as for mikao.
  if (at.getTime() < Date.now() - 5 * minute) {
    return none("This time is over. Choose a later one.");
  }
  return { at, problem: null };
}

/** The reverse of chosen, but for the seconds. */
export function scheduleOf(at: Date): Schedule {
  const local = localTime(at);
  const [, other] = timesOf(local);
  return {
    local,
    second: other === undefined ? null : at.getTime() >= other.getTime(),
  };
}

/** The next full hour that is not too close. */
export function nextHour(): Schedule {
  const at = new Date(Date.now() + 90 * minute);
  at.setMinutes(0, 0, 0);
  return scheduleOf(at);
}

/** What this browser calls its time zone, such as "Asia/Jakarta". */
export const zoneName = () => Intl.DateTimeFormat().resolvedOptions().timeZone;
