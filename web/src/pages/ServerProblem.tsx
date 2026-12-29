import { Plug, RefreshCw, Server } from "lucide-react";
import { useAccounts } from "../accounts";
import { Link, useNavigate } from "../Link";
import type { ServerProblem as Data } from "../pagedata.gen";
import { Time } from "../Time";

const titles: Record<string, string> = {
  not_found_on_server: "Not found",
  user_unresolved: "Not found",
  timeline_off: "This timeline is turned off",
  no_timeline: "There is no such timeline",
  not_supported: "Not possible yet",
  permission_missing: "Not allowed",
  approval_needed: "Your approval is needed",
  rate_limited: "Too many requests",
  note_hidden: "Not allowed",
  not_to_pass_on: "Not allowed",
  not_to_quote: "Not allowed",
};

/** These are nothing that the server has said. */
const ofMikao = ["not_supported", "approval_needed"];

export const titleOf = ({ code }: Data) =>
  titles[code] ?? "A problem with the server";

export function ServerProblem({ data }: { data: Data }) {
  const { current } = useAccounts();
  const { reload } = useNavigate();
  const { code, message, retryAt } = data;
  return (
    <div className="nothing">
      <Server />
      <h1>{titleOf(data)}</h1>
      <p>{message}</p>
      {code === "not_found_on_server" && (
        <p>
          It may have been deleted or suspended, or this account may not see it.
        </p>
      )}
      {["permission_missing", "approval_needed"].includes(code) && (
        <p>
          <Link className="button" href="/settings/connections">
            <Plug />
            Go to your connections
          </Link>
        </p>
      )}
      {retryAt !== null && (
        <p>
          You can try again at this time: <Time value={retryAt} exact />
        </p>
      )}
      {current && !ofMikao.includes(code) && (
        <p className="muted">
          This is about {current.address.replace(/.*@/, "")}. mikao itself
          works.
        </p>
      )}
      <p>
        {/* Without the script, it loads the document again. */}
        <Link className="button main-button" href="" follow={reload}>
          <RefreshCw />
          Try again
        </Link>
      </p>
    </div>
  );
}
