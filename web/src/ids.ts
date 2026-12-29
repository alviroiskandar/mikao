/**
 * Whether a note or notification came after another one, by their ids. Those of
 * Misskey are in the order of the alphabet. Those of Mastodon are numbers, which
 * get longer.
 */
export function isAfter(id: string, other: string): boolean {
  const areNumbers = /^\d+$/.test(id) && /^\d+$/.test(other);
  return areNumbers && id.length !== other.length
    ? id.length > other.length
    : id > other;
}
