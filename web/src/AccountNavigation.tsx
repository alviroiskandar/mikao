import { useContext } from "react";

import { Link } from "./Link";
import { AccountPath, useAccountPages } from "./notes/account";
import type { Page, TimelineName } from "./pagedata.gen";

interface Section {
  /** Below the path of the account. */
  path: string;
  label: string;
  isShown: (page: Page) => boolean;
}

export const timelineLabels: Record<TimelineName, string> = {
  home: "Home",
  local: "Local",
  social: "Social",
  global: "Global",
};

/**
 * The parts of an account. A timeline that its server turns off is there
 * too, and its page says so: to know before would take another call for
 * every page.
 */
const sections: Section[] = [
  ...Object.entries(timelineLabels).map(([name, label]) => ({
    path: `/${name}`,
    label,
    isShown: (page: Page) =>
      page.name === "timeline" && page.data.name === name,
  })),
];

/** Leads to the parts of the account whose page is shown. */
export function AccountNavigation({ page }: { page: Page }) {
  const base = useContext(AccountPath);
  const pages = useAccountPages();
  const username = base.slice("/a/".length, base.lastIndexOf("@"));
  return (
    <nav className="sections" aria-label="This account">
      {sections.map(({ path, label, isShown }) => (
        <Link
          key={path}
          href={base + path}
          aria-current={isShown(page) ? "page" : undefined}
        >
          {label}
        </Link>
      ))}
      <Link
        href={pages.user(username, "")}
        aria-current={
          page.name === "user-profile" && page.data.profile.self
            ? "page"
            : undefined
        }
      >
        Profile
      </Link>
    </nav>
  );
}
