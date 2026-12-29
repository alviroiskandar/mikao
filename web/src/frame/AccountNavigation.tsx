import {
  Bell,
  CalendarClock,
  CircleUserRound,
  House,
  SquarePen,
  UserRoundPlus,
} from "lucide-react";
import { useContext } from "react";

import { useAccounts } from "../accounts";
import { AccountPath, useAccountPages } from "../notes/account";
import type { Page } from "../pagedata.gen";
import { ProblemMark } from "../scheduled/ProblemMark";
import { UnreadMark, useUnread, useUnreadOf } from "../unread";
import { NavigationLink } from "./NavigationLink";

/**
 * Leads to the parts of the account whose page is shown. The order is that of
 * wide screens; frame.css puts "Write" into the middle on small ones, which
 * have room for five.
 */
export function AccountNavigation({ page }: { page: Page }) {
  const base = useContext(AccountPath);
  const pages = useAccountPages();
  const username = base.slice("/a/".length, base.lastIndexOf("@"));
  const { current } = useAccounts();
  const unread = useUnreadOf(current === null ? [] : [current]);
  const { counts } = useUnread();
  if (current === null) return null;
  const { can, scheduledProblems } = current;
  const { name } = page;
  return (
    <nav className="navigation" aria-label="This account">
      <NavigationLink
        href={`${base}/home`}
        label="Timelines"
        icon={House}
        isShown={name === "timeline"}
      />
      {can.notifications && (
        <NavigationLink
          href={`${base}/notifications`}
          label="Notifications"
          icon={Bell}
          isShown={name === "notifications"}
        >
          <UnreadMark count={unread} />
        </NavigationLink>
      )}
      {can.write && (
        <NavigationLink
          href={`${base}/scheduled`}
          label="Scheduled"
          icon={CalendarClock}
          isShown={name === "scheduled" || name === "edit-scheduled"}
        >
          <ProblemMark count={scheduledProblems} />
        </NavigationLink>
      )}
      <NavigationLink
        href={pages.user(username, "")}
        label="Profile"
        icon={CircleUserRound}
        isShown={name === "user-profile" && page.data.profile.self}
      />
      {/* Only shown while somebody waits. The page of notifications leads
          there, too, as small screens have no room for it here. */}
      {counts[current.id]?.followRequests && (
        <NavigationLink
          className="wide-only"
          href={`${base}/follow-requests`}
          label="Follow requests"
          icon={UserRoundPlus}
          isShown={name === "follow-requests"}
        />
      )}
      {can.write && (
        <NavigationLink
          className="write"
          href={`${base}/compose`}
          label="Write"
          icon={SquarePen}
          isShown={name === "compose"}
        />
      )}
    </nav>
  );
}
