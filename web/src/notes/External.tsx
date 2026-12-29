import type { ComponentProps, ReactNode } from "react";

interface Props
  extends Pick<
    ComponentProps<"a">,
    "className" | "title" | "onClick" | "aria-haspopup"
  > {
  url: URL;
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
