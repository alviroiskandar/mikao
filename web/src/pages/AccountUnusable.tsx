import { CalendarClock, Plug } from "lucide-react";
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
        <Link className="button main-button" href="/settings/connections">
          <Plug />
          Go to your connections
        </Link>
      </p>
      <p>
        <Link className="button" href={`${accountPath(account)}/scheduled`}>
          <CalendarClock />
          Show its scheduled posts
        </Link>
      </p>
    </>
  );
}
