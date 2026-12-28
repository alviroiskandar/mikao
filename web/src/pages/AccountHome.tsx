import { explain } from "../accounts";
import type { AccountHome as Data } from "../pagedata.gen";

export function AccountHome({ data: { account } }: { data: Data }) {
  return (
    <>
      <h1>{account.address}</h1>
      <p>{explain(account.state, null)}</p>
      <p>mikao cannot show its timelines yet.</p>
    </>
  );
}
