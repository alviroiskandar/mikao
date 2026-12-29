import {
  CircleQuestionMark,
  Layers,
  type LucideIcon,
  Plug,
  ScrollText,
  Settings,
  SlidersHorizontal,
  UsersRound,
} from "lucide-react";

import type { Page, Reader } from "../pagedata.gen";
import { NavigationLink } from "./NavigationLink";

const administration: Record<string, LucideIcon> = {
  "/admin/users": UsersRound,
  "/admin/connections": Plug,
  "/admin/audit": ScrollText,
  "/admin/settings": SlidersHorizontal,
};

/** Which part of the administration a page belongs to. */
const sections: Partial<Record<Page["name"], string>> = {
  "admin-users": "/admin/users",
  "admin-new-user": "/admin/users",
  "admin-user": "/admin/users",
  "admin-connections": "/admin/connections",
  "admin-audit": "/admin/audit",
  "system-settings": "/admin/settings",
};

export const isAdministration = ({ name }: Page) =>
  sections[name] !== undefined;

/**
 * Leads to the parts of the administration. Go says which of them the reader
 * may use; internal/web/admin.go lists them.
 */
export function AdministrationNavigation({
  page,
  reader,
}: {
  page: Page;
  reader: Reader;
}) {
  return (
    <nav className="navigation" aria-label="Administration">
      {reader.administration.map(({ path, label }) => (
        <NavigationLink
          key={path}
          href={path}
          label={label}
          icon={administration[path] ?? CircleQuestionMark}
          isShown={sections[page.name] === path}
        />
      ))}
    </nav>
  );
}

/** Where the list of one's accounts is. In advanced mode "/" has the columns. */
export const startPath = (advanced: boolean) => (advanced ? "/accounts" : "/");

/** Leads to what belongs to the reader and to none of their accounts. */
export function UserNavigation({
  page: { name },
  advanced,
}: {
  page: Page;
  advanced: boolean;
}) {
  return (
    <nav className="navigation" aria-label="Your user">
      <NavigationLink
        href={startPath(advanced)}
        label="Accounts"
        icon={Layers}
        isShown={name === "start"}
      />
      <NavigationLink
        href="/settings/connections"
        label="Connections"
        icon={Plug}
        isShown={name === "connection-settings" || name === "miauth-return"}
      />
      <NavigationLink
        href="/settings/account"
        label="Settings"
        icon={Settings}
        isShown={name === "account-settings"}
      />
    </nav>
  );
}
