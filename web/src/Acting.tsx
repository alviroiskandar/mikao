import type { ReactNode } from "react";

import { Avatar } from "./Avatar";
import { Address } from "./frame/AccountSwitcher";
import type { Account } from "./pagedata.gen";

interface Props {
  account: Account;
  /** Says what happens with it, such as "Reply as". */
  children: ReactNode;
}

/** Shows which account does something, in its colour. */
export function Acting({ account, children }: Props) {
  return (
    <p className="acting">
      <Avatar url={account.avatarUrl} />
      <span>
        <small>{children}</small> <Address address={account.address} />
      </span>
    </p>
  );
}
