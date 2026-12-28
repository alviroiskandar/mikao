import { useNow } from "./browser";

const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

interface Props {
  /** An ISO 8601 time, or milliseconds since 1970. */
  value: string | number;
  /** Shows the date and time along with how long ago it is. */
  exact?: boolean;
}

/** A time: absolute and in UTC at first, then relative and local. */
export function Time({ value, exact = false }: Props) {
  const now = useNow();
  const date = new Date(value);
  const time = date.getTime();
  if (Number.isNaN(time)) return "unknown time";

  const absolute = now === null ? utc(date) : local(date);
  let text = absolute;
  if (now !== null) {
    const relative = describe(time - now);
    if (exact) text = relative ? `${absolute} (${relative})` : absolute;
    else text = relative ?? absolute.slice(0, -6);
  }
  return (
    <time dateTime={date.toISOString()} title={absolute}>
      {text}
    </time>
  );
}

/** Returns nothing for times more than a week away. */
function describe(difference: number): string | null {
  const distance = Math.abs(difference);
  if (distance < minute) return "just now";
  if (distance >= 7 * day) return null;
  const amount =
    distance < hour
      ? `${Math.floor(distance / minute)} min`
      : distance < day
        ? `${Math.floor(distance / hour)} h`
        : `${Math.floor(distance / day)} d`;
  return difference < 0 ? `${amount} ago` : `in ${amount}`;
}

// Not Intl, whose output differs between versions of Node and browsers.
const utc = (date: Date) =>
  `${date.toISOString().slice(0, -8).replace("T", " ")} UTC`;

function local(date: Date): string {
  const two = (n: number) => String(n).padStart(2, "0");
  const days = [date.getFullYear(), date.getMonth() + 1, date.getDate()];
  return `${days.map(two).join("-")} ${two(date.getHours())}:${two(date.getMinutes())}`;
}
