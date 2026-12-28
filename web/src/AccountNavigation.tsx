import { useContext } from "react";

import { useAccounts } from "./accounts";
import { Link } from "./Link";
import { AccountPath, useAccountPages } from "./notes/account";
import type { Page, TimelineName } from "./pagedata.gen";
import { ProblemMark } from "./scheduled/ProblemMark";
import { UnreadMark, useUnread, useUnreadOf } from "./unread";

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

const notifications = "/notifications";
const scheduled = "/scheduled";
/** Only shown while somebody waits for an answer. */
const followRequests = "/follow-requests";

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
  {
    path: notifications,
    label: "Notifications",
    isShown: (page) => page.name === "notifications",
  },
  {
    path: "/compose",
    label: "Write",
    isShown: (page) => page.name === "compose",
  },
  {
    path: scheduled,
    label: "Scheduled",
    isShown: (page) => ["scheduled", "edit-scheduled"].includes(page.name),
  },
];

/** Leads to the parts of the account whose page is shown. */
export function AccountNavigation({ page }: { page: Page }) {
  const base = useContext(AccountPath);
  const pages = useAccountPages();
  const username = base.slice("/a/".length, base.lastIndexOf("@"));
  const { current } = useAccounts();
  const unread = useUnreadOf(current === null ? [] : [current]);
  const { counts } = useUnread();
  return (
    <nav className="sections" aria-label="This account">
      {sections.map(({ path, label, isShown }) => (
        <Link
          key={path}
          href={base + path}
          aria-current={isShown(page) ? "page" : undefined}
        >
          {label}
          {path === notifications && (
            <>
              {" "}
              <UnreadMark count={unread} />
            </>
          )}
          {path === scheduled && current !== null && (
            <>
              {" "}
              <ProblemMark count={current.scheduledProblems} />
            </>
          )}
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
      {current !== null && counts[current.id]?.followRequests && (
        <Link
          href={base + followRequests}
          aria-current={page.name === "follow-requests" ? "page" : undefined}
        >
          Follow requests
        </Link>
      )}
    </nav>
  );
}
