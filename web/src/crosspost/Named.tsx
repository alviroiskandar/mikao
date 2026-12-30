import { Avatar } from "../Avatar";
import { Address } from "../frame/AccountSwitcher";
import type { Account } from "../pagedata.gen";

/** An account by its photo and names. The color alone never says it. */
export function Named({ account }: { account: Account }) {
  return (
    <span className="crosspost-name">
      <Avatar url={account.avatarUrl} />
      <span>
        {account.displayName && (
          <strong>
            <bdi>{account.displayName}</bdi>
          </strong>
        )}
        <Address address={account.address} />
      </span>
    </span>
  );
}
