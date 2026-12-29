import { Radio, RefreshCw } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";

import { Link } from "../Link";

interface Props {
  heading?: ReactNode;
  /** Whether new ones appear by themselves. */
  live: boolean;
  /** What the list of the page has. */
  what: string;
  children?: ReactNode;
}

/** The start of a page with a list to which something is added. */
export function PageHead({ heading, live, what, children }: Props) {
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

/** Loads the list again. Its text shows when the pointer is on it. */
export function LookLink({ children, ...props }: ComponentProps<typeof Link>) {
  return (
    <Link {...props} className="button plain" title={String(children)}>
      <RefreshCw />
      <span className="visually-hidden">{children}</span>
    </Link>
  );
}
