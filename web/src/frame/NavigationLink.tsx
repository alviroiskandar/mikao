import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { Link } from "../Link";

interface Props {
  href: string;
  label: string;
  icon: LucideIcon;
  /** Whether the page that is shown belongs to it. */
  isShown: boolean;
  className?: string;
  /** A number that waits there. */
  children?: ReactNode;
}

/** An entry of the navigation, whose form depends on the screen. */
export function NavigationLink({
  href,
  label,
  icon: Icon,
  isShown,
  className,
  children,
}: Props) {
  return (
    <Link
      className={className}
      href={href}
      aria-current={isShown ? "page" : undefined}
    >
      <span className="pill">
        <Icon />
      </span>
      <span className="label">{label}</span>
      {children && <> {children}</>}
    </Link>
  );
}
