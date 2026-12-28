import { accountPath, explain } from "../accounts";
import { Link } from "../Link";
import type { AccountUnusable as Data } from "../pagedata.gen";

export function AccountUnusable({ data }: { data: Data }) {
  const { account, disabledBy } = data;
  return (
    <>
      <h1>{account.address} cannot be used</h1>
      <p>{explain(account.state, disabledBy)}</p>
      <p>
        <Link href="/settings/connections">Go to your connections</Link>
      </p>
      <p>
        <Link href={`${accountPath(account)}/scheduled`}>
          Show its scheduled posts
        </Link>
      </p>
    </>
  );
}
