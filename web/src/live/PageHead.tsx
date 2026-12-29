import { Radio, RefreshCw } from "lucide-react";
import type { ReactNode } from "react";

import { Problem, useAction } from "../Form";
import { Link, useNavigate } from "../Link";
import { useLoaded } from "../loaded";

interface Props {
  heading?: ReactNode;
  /** Whether new ones appear by themselves. */
  live?: boolean;
  /** What the list of the page has, if it can be live. */
  what?: string;
  children?: ReactNode;
}

/** The start of a page that stays in memory, or of its list. */
export function PageHead({ heading, live = false, what, children }: Props) {
  const sentence = `New ${what} appear by themselves.`;
  return (
    <div className="page-head">
      {heading}
      {live && (
        <span className="live" title={sentence}>
          <Radio />
          <span aria-hidden="true">Live</span>
          <span className="visually-hidden">{sentence}</span>
        </span>
      )}
      {children}
    </div>
  );
}

interface RefreshProps {
  /** Where the page is; empty for the address that the browser shows. */
  href?: string;
  /** What it says when the pointer is on it. */
  children?: string;
}

/**
 * Loads the page anew. The page stays if that fails, and until then. While the
 * page is asked for by itself, this shows that too, and why it has failed.
 */
export function Refresh({ href = "", children = "Load again" }: RefreshProps) {
  const { reload, refresh } = useNavigate();
  const { isAsking, problem } = useLoaded();
  const { run, busy, error } = useAction(async () => {
    if (refresh) await refresh();
    else reload();
  });
  const isBusy = busy || isAsking;
  const failure = error || (busy ? "" : problem);
  return (
    <>
      <Link
        href={href}
        follow={() => void run()}
        className="button plain refresh"
        title={isBusy ? "Loading" : children}
        aria-busy={isBusy}
      >
        <RefreshCw />
        <span className="visually-hidden">{children}</span>
      </Link>
      {failure && <Problem text={`This page may be old. ${failure}`} />}
    </>
  );
}
