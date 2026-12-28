import { Avatar } from "./Avatar";
import { accountPath, problemOf, useAccounts } from "./accounts";
import { Link } from "./Link";
import type { Account } from "./pagedata.gen";
import { UnreadMark, useUnreadOf } from "./unread";

/**
 * Shows in the header which account the page belongs to, and leads to the
 * others. These are plain links, so they can be opened in tabs. It opens
 * without the script.
 */
export function AccountSwitcher() {
  const { current, all } = useAccounts();
  // The navigation of the current one has its own mark.
  const elsewhere = useUnreadOf(all.filter(({ id }) => id !== current?.id));
  if (all.length === 0) return null;
  return (
    // The key closes it when another account is shown.
    <details key={current?.id} className="switcher">
      <summary>
        {current === null ? "Your accounts" : <Name account={current} />}{" "}
        {elsewhere > 0 && (
          <span className="elsewhere">
            {current !== null && "others: "}
            <UnreadMark count={elsewhere} />
          </span>
        )}
      </summary>
      <nav aria-label="Accounts">
        <ul className="accounts">
          {all.map((account) => (
            <li key={account.id}>
              <Link
                href={`${accountPath(account)}/home`}
                aria-current={account.id === current?.id ? "true" : undefined}
              >
                <Name account={account} />
              </Link>{" "}
              <UnreadLink account={account} />
            </li>
          ))}
        </ul>
        <Link href="/settings/connections">Manage your connections</Link>
      </nav>
    </details>
  );
}

/** Leads to the notifications of an account that has unread ones. */
function UnreadLink({ account }: { account: Account }) {
  const count = useUnreadOf([account]);
  if (count === 0) return null;
  return (
    <Link
      href={`${accountPath(account)}/notifications`}
      aria-label={`${count} unread notifications of ${account.address}`}
    >
      <UnreadMark count={count} />
    </Link>
  );
}

/** Identifies an account by its address; anybody can take any name. */
export function Name({ account }: { account: Account }) {
  const problem = problemOf(account.state);
  return (
    <span className="account">
      <Avatar url={account.avatarUrl} />
      <span>
        {account.displayName && (
          <>
            <bdi>{account.displayName}</bdi>{" "}
          </>
        )}
        <strong>{account.address}</strong>
        {problem && <small> ({problem})</small>}
      </span>
    </span>
  );
}
