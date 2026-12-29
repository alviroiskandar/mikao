import { useContext } from "react";

import { useAccounts } from "./accounts";
import { Link } from "./Link";
import { AccountPath, useAccountPages } from "./notes/account";
import type { Abilities, Page, TimelineName } from "./pagedata.gen";
import { ProblemMark } from "./scheduled/ProblemMark";
import { UnreadMark, useUnread, useUnreadOf } from "./unread";
import { wordsOf } from "./words";

interface Section {
  /** Below the path of the account. */
  path: string;
  label: string;
  /** What it takes to use it. */
  isPossible: (can: Abilities) => boolean;
  isShown: (page: Page) => boolean;
}

const notifications = "/notifications";
const scheduled = "/scheduled";
/** Only shown while somebody waits for an answer. */
const followRequests = "/follow-requests";

const timelineSection = (name: TimelineName, label: string): Section => ({
  path: `/${name}`,
  label,
  isPossible: ({ timelines }) => timelines.includes(name),
  isShown: (page) => page.name === "timeline" && page.data.name === name,
});

/**
 * The parts of an account besides its timelines. A timeline that its server turns off is there
 * too, and its page says so: to know before would take another call for
 * every page.
 */
const sections: Section[] = [
  {
    path: notifications,
    label: "Notifications",
    isPossible: (can) => can.notifications,
    isShown: (page) => page.name === "notifications",
  },
  {
    path: "/compose",
    label: "Write",
    isPossible: (can) => can.write,
    isShown: (page) => page.name === "compose",
  },
  {
    path: scheduled,
    label: "Scheduled",
    isPossible: (can) => can.write,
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
  if (current === null) return null;
  const { timelines } = wordsOf(current);
  const shown = [
    ...current.can.timelines.map((name) =>
      timelineSection(name, timelines[name]),
    ),
    ...sections,
  ].filter(({ isPossible }) => isPossible(current.can));
  return (
    <nav className="sections" aria-label="This account">
      {shown.map(({ path, label, isShown }) => (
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
