import { useEffect, useState } from "react";

const units = [
  ["day", 86_400],
  ["hour", 3_600],
  ["minute", 60],
] as const;

/** The same everywhere, whatever the time zone and language. */
const absolute = (iso: string) =>
  `${iso.slice(0, 10)} ${iso.slice(11, 16)} UTC`;

function relative(iso: string, now: number): string {
  const seconds = Math.round((Date.parse(iso) - now) / 1000);
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) {
      const format = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
      return format.format(Math.trunc(seconds / size), unit);
    }
  }
  return "just now";
}

/** A time from Go, in UTC until the script runs, then relative. */
export function Time({ value }: { value: string }) {
  const [now, setNow] = useState<number>();
  useEffect(() => {
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(timer);
  }, []);
  return (
    <time dateTime={value} title={absolute(value)}>
      {now === undefined ? absolute(value) : relative(value, now)}
    </time>
  );
}
