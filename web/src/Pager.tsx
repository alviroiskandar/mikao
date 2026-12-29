import { ChevronRight, ChevronsLeft } from "lucide-react";

import { Link } from "./Link";

interface Props {
  /** The path of the list. */
  path: string;
  first: boolean;
  /** What asks for the next part, or null if this is the last. */
  next: string | null;
}

/** Leads through a list that is shown in parts. */
export function Pager({ path, first, next }: Props) {
  if (first && next === null) return null;
  return (
    <nav className="pager" aria-label="Pages of the list">
      {!first && (
        <Link className="button" href={path}>
          <ChevronsLeft />
          First page
        </Link>
      )}
      {next !== null && (
        <Link
          className="button"
          href={`${path}?after=${encodeURIComponent(next)}`}
        >
          Next page
          <ChevronRight />
        </Link>
      )}
    </nav>
  );
}
