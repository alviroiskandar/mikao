import { Name } from "../AccountSwitcher";
import { accountPath, useAccounts } from "../accounts";
import { Link } from "../Link";
import type { Start as Data } from "../pagedata.gen";

export function Start({ data }: { data: Data }) {
  const { all } = useAccounts();
  return (
    <>
      <h1>Your accounts</h1>
      {all.length === 0 && <p>You have no Misskey accounts here yet.</p>}
      <ul className="accounts">
        {all.map((account) => (
          <li key={account.id}>
            <Link href={`${accountPath(account)}/home`}>
              <Name account={account} />
            </Link>
          </li>
        ))}
      </ul>
      {all.length > 0 && (
        <p>
          <Link href="/settings/connections">Manage your connections</Link>
        </p>
      )}
      {all.length === 0 && data.open && (
        <p>
          <Link href="/settings/connections">Connect your first account</Link>
        </p>
      )}
      {!data.open && <p>No further accounts may be connected at the moment.</p>}
    </>
  );
}
