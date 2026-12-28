import { Avatar } from "./Avatar";
import { accountPath, problemOf, useAccounts } from "./accounts";
import { Link } from "./Link";
import type { Account } from "./pagedata.gen";

/**
 * Shows in the header which account the page belongs to, and leads to the
 * others. These are plain links, so they can be opened in tabs. It opens
 * without the script.
 */
export function AccountSwitcher() {
  const { current, all } = useAccounts();
  if (all.length === 0) return null;
  return (
    // The key closes it when another account is shown.
    <details key={current?.id} className="switcher">
      <summary>
        {current === null ? "Your accounts" : <Name account={current} />}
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
              </Link>
            </li>
          ))}
        </ul>
        <Link href="/settings/connections">Manage your connections</Link>
      </nav>
    </details>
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
