import type { ReactNode } from "react";

interface Props {
  url: URL;
  className?: string;
  title?: string;
  children: ReactNode;
}

/** A link that a stranger wrote. The other site learns nothing of mikao. */
export function External({ url, children, ...props }: Props) {
  return (
    <a
      {...props}
      href={url.href}
      target="_blank"
      rel="nofollow ugc noopener noreferrer"
      referrerPolicy="no-referrer"
    >
      {children}
    </a>
  );
}
