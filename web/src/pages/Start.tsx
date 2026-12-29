import { Layers, Plug } from "lucide-react";
import { useAccounts } from "../accounts";
import { AccountList } from "../frame/AccountSwitcher";
import { Link } from "../Link";
import type { Start as Data } from "../pagedata.gen";

export function Start({ data }: { data: Data }) {
  const { all } = useAccounts();
  return (
    <>
      <h1>Your accounts</h1>
      {all.length === 0 && (
        <div className="nothing">
          <Layers />
          <p>You have no accounts here yet.</p>
          {data.open && (
            <Link className="button main-button" href="/settings/connections">
              <Plug />
              Connect your first account
            </Link>
          )}
        </div>
      )}
      <AccountList accounts={all} current={null} />
      {all.length > 0 && (
        <p>
          <Link className="button" href="/settings/connections">
            <Plug />
            Manage your connections
          </Link>
        </p>
      )}
      {!data.open && <p>No further accounts may be connected at the moment.</p>}
    </>
  );
}
