import { ChevronsUpDown, Layers, Plug, Shield } from "lucide-react";
import type { ReactNode } from "react";

import { Avatar } from "../Avatar";
import { accountPath, hueOf, problemOf, useAccounts } from "../accounts";
import { Link } from "../Link";
import type { Account } from "../pagedata.gen";
import { ProblemMark } from "../scheduled/ProblemMark";
import { UnreadMark, useUnreadOf } from "../unread";
import { Popover } from "./Popover";

/**
 * Shows which account the page belongs to, and leads to the others. These are
 * plain links, so they can be opened in tabs. The list lies over the page
 * once the button is pressed; wide screens show it at all times, as pictures.
 */
export function AccountSwitcher({
  isAdministration,
}: {
  isAdministration: boolean;
}) {
  const { current, all } = useAccounts();
  // The navigation of the current one has its own mark.
  const others = all.filter(({ id }) => id !== current?.id);
  const elsewhere = useUnreadOf(others);
  const problems = others.reduce(
    (sum, { scheduledProblems }) => sum + scheduledProblems,
    0,
  );
  if (all.length === 0) return null;
  return (
    <>
      <button type="button" className="who" popoverTarget="accounts">
        {current === null ? (
          <Nobody isAdministration={isAdministration} />
        ) : (
          <Name account={current} />
        )}
        {elsewhere + problems > 0 && (
          <span className="elsewhere">
            {current !== null && (
              <span className="visually-hidden"> others: </span>
            )}
            <UnreadMark count={elsewhere} /> <ProblemMark count={problems} />
          </span>
        )}
        <ChevronsUpDown />
      </button>
      <Popover id="accounts" className="sheet accounts" aria-label="Accounts">
        <strong className="sheet-title">Your accounts</strong>
        <AccountList accounts={all} current={current} />
        <Link className="menu-item" href="/settings/connections">
          <Plug />
          <span className="label">Manage your connections</span>
        </Link>
      </Popover>
    </>
  );
}

function Nobody({ isAdministration }: { isAdministration: boolean }) {
  return (
    <span className="account">
      <span className="account-avatar icon">
        {isAdministration ? <Shield /> : <Layers />}
      </span>
      <span className="names">
        <strong>{isAdministration ? "Administration" : "mikao"}</strong>{" "}
        <small>Your accounts</small>
      </span>
    </span>
  );
}

interface ListProps {
  accounts: Account[];
  current: Account | null;
}

/** Links to accounts, with what waits there. */
export function AccountList({ accounts, current }: ListProps) {
  return (
    <ul className="account-list">
      {accounts.map((account) => (
        <li key={account.id} className={hueOf(account, accounts)}>
          <Link
            href={`${accountPath(account)}/home`}
            // The name does not show where there are only pictures.
            title={account.address}
            aria-current={account.id === current?.id ? "true" : undefined}
          >
            <Name account={account} />
          </Link>{" "}
          <UnreadLink account={account} />{" "}
          {account.scheduledProblems > 0 && (
            <Link
              className="mark"
              href={`${accountPath(account)}/scheduled`}
              aria-label={`${account.scheduledProblems} scheduled posts of ${account.address} were not posted as planned`}
            >
              <ProblemMark count={account.scheduledProblems} />
            </Link>
          )}
        </li>
      ))}
    </ul>
  );
}

/** Leads to the notifications of an account that has unread ones. */
function UnreadLink({ account }: { account: Account }) {
  const count = useUnreadOf([account]);
  if (count === 0) return null;
  return (
    <Link
      className="mark"
      href={`${accountPath(account)}/notifications`}
      aria-label={`${count} unread notifications of ${account.address}`}
    >
      <UnreadMark count={count} />
    </Link>
  );
}

/** Identifies an account by its address; anybody can take any name. */
export function Name({ account }: { account: Omit<Account, "can" | "lacks"> }) {
  const problem = problemOf(account.state);
  return (
    <span className="account">
      <Avatar url={account.avatarUrl} />
      <span className="names">
        <Address address={account.address} />{" "}
        {account.displayName && (
          <small className="display-name">
            <bdi>{account.displayName}</bdi>
          </small>
        )}
        {problem && <small> ({problem})</small>}
      </span>
    </span>
  );
}

/** An address, whose host starts a new line if there is no room for both. */
export function Address({ address }: { address: string }): ReactNode {
  const at = address.lastIndexOf("@");
  return (
    <strong className="address">
      {address.slice(0, at)}
      <wbr />
      <span className="host">{address.slice(at)}</span>
    </strong>
  );
}
