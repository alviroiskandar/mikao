/** Shows how many scheduled posts were not posted as planned, if any. */
export function ProblemMark({ count }: { count: number }) {
  if (count === 0) return null;
  return (
    <span className="unread problems">
      {count}
      <span className="visually-hidden"> not posted as planned</span>
    </span>
  );
}
