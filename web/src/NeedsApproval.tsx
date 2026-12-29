import { Plug, ShieldCheck } from "lucide-react";
import { useAccounts } from "./accounts";
import { Link } from "./Link";
import type { Permission } from "./pagedata.gen";

/** Whether the token of the account whose page is shown lacks a permission. */
export const useLacks = (permission: Permission) =>
  useAccounts().current?.lacks.includes(permission) ?? false;

/** Stands in place of what a token of before does not allow. */
export function NeedsApproval({ to }: { to: string }) {
  return (
    <div className="notice with-sign">
      <ShieldCheck />
      <div>
        <p>To {to}, mikao needs your approval on the server again.</p>
        <Link className="button" href="/settings/connections">
          <Plug />
          Go to your connections
        </Link>
      </div>
    </div>
  );
}
