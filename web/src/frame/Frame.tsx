import {
  Columns2,
  Layers,
  LogIn,
  LogOut,
  Plug,
  Plus,
  Settings,
  Shield,
  Sun,
} from "lucide-react";
import type { ReactNode } from "react";

import { forgetAccounts, hueOf, isAnythingKept } from "../accounts";
import { send } from "../api";
import { ActionButton } from "../Form";
import { Link, useNavigate } from "../Link";
import type { Reader, View } from "../pagedata.gen";
import { forgetUnsent } from "../unsent";
import { AccountNavigation } from "./AccountNavigation";
import { AccountSwitcher } from "./AccountSwitcher";
import { ModePicker } from "./ModePicker";
import { Popover } from "./Popover";
import { PopularTags } from "./PopularTags";
import { ThemePicker } from "./ThemePicker";
import {
  AdministrationNavigation,
  isAdministration,
  startPath,
  UserNavigation,
} from "./UserNavigation";
import "./frame.css";

interface Props {
  view: View;
  /** The theme of the document. */
  theme: View["theme"];
  /** The page itself. */
  children: ReactNode;
}

/**
 * What surrounds every page. It has the colour of the account that the page
 * belongs to, or none. There is one of everything; frame.css arranges it for
 * small and wide screens, since the server does not know which one it is.
 */
export function Frame({ view, theme, children }: Props) {
  const { user, account, accounts, page, advanced = false } = view;
  if (user === null) {
    return (
      <div className="frame outside">
        <header className="bar">
          <Brand />
          <button
            type="button"
            className="plain"
            popoverTarget="menu"
            aria-label="Theme"
          >
            <Sun />
          </button>
          <Popover id="menu" className="sheet menu" aria-label="mikao">
            <ThemePicker initial={theme} />
          </Popover>
          <Link className="button" href="/login">
            <LogIn />
            Log in
          </Link>
        </header>
        {children}
      </div>
    );
  }
  const administers = isAdministration(page);
  const hasColumns = page.name === "columns";
  const hue = account === null ? "" : hueOf(account, accounts);
  return (
    <div className={`frame inside ${hue} ${hasColumns ? "advanced" : ""}`}>
      <header className="bar">
        {accounts.length === 0 && <Brand />}
        <AccountSwitcher isAdministration={administers} />
        {administers ? (
          <AdministrationNavigation page={page} reader={user} />
        ) : hasColumns ? (
          <button
            type="button"
            className="plain open-add"
            popoverTarget="add-column"
            aria-label="Add a column"
            title="Add a column"
          >
            <Plus />
          </button>
        ) : account === null ? (
          <UserNavigation page={page} advanced={advanced} />
        ) : (
          account.state === "active" && <AccountNavigation page={page} />
        )}
        <button
          type="button"
          className="plain open-menu"
          popoverTarget="menu"
          aria-label={`Menu of ${user.name}`}
        >
          <Settings />
          <span className="label">{user.name}</span>
        </button>
        <Menu user={user} theme={theme} advanced={advanced} />
      </header>
      {children}
      {account?.state === "active" && !hasColumns && (
        <PopularTags key={account.id} account={account} />
      )}
    </div>
  );
}

function Brand() {
  return (
    <Link className="brand" href="/">
      <img src="/favicon.svg" alt="" width="32" height="32" />
      mikao
    </Link>
  );
}

interface MenuProps {
  user: Reader;
  theme: View["theme"];
  advanced: boolean;
}

function Menu({ user, theme, advanced }: MenuProps) {
  const { leave } = useNavigate();
  const [section] = user.administration;
  return (
    <Popover id="menu" className="sheet menu" aria-label="mikao">
      {advanced && (
        <Link className="menu-item" href="/columns">
          <Columns2 />
          Your columns
        </Link>
      )}
      <Link className="menu-item" href={startPath(advanced)}>
        <Layers />
        Your accounts
      </Link>
      <Link className="menu-item" href="/settings/connections">
        <Plug />
        Your connections
      </Link>
      <Link className="menu-item" href="/settings/account">
        <Settings />
        Settings
      </Link>
      {section && (
        <Link className="menu-item" href={section.path}>
          <Shield />
          Administration
        </Link>
      )}
      <ModePicker advanced={advanced} />
      <ThemePicker initial={theme} />
      <ActionButton
        className="menu-item"
        action={async () => {
          if (
            isAnythingKept() &&
            !confirm(
              "Log out? The drafts of all your accounts in this browser will be deleted.",
            )
          ) {
            return;
          }
          await send("POST", "/logout");
          forgetAccounts();
          forgetUnsent();
          // A document, so that nothing private is left in this one.
          leave("/");
        }}
      >
        <LogOut />
        Log out
      </ActionButton>
    </Popover>
  );
}
