import { type ReactNode, useContext } from "react";

import { Link, ReaderContext } from "./Link";

interface Props {
  /** The path of the part this page belongs to. */
  section: string;
  children: ReactNode;
}

/**
 * The frame of every page under /admin. Go says which parts the reader
 * may use; internal/web/admin.go lists them.
 */
export function Administration({ section, children }: Props) {
  const sections = useContext(ReaderContext)?.administration ?? [];
  return (
    <>
      <nav className="sections" aria-label="Administration">
        {sections.map(({ path, label }) => (
          <Link
            key={path}
            href={path}
            aria-current={path === section ? "true" : undefined}
          >
            {label}
          </Link>
        ))}
      </nav>
      {children}
    </>
  );
}

interface PagerProps {
  /** The path of the list. */
  path: string;
  first: boolean;
  /** What asks for the next part, or null if this is the last. */
  next: string | null;
}

/** Leads through a list that is shown in parts. */
export function Pager({ path, first, next }: PagerProps) {
  if (first && next === null) return null;
  return (
    <nav className="pager" aria-label="Pages of the list">
      {!first && <Link href={path}>First page</Link>}
      {next !== null && (
        <Link href={`${path}?after=${encodeURIComponent(next)}`}>
          Next page
        </Link>
      )}
    </nav>
  );
}
