import { House, Plug } from "lucide-react";
import { useEffect, useState } from "react";

import { accountPath } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton } from "../Form";
import { Link, useNavigate } from "../Link";
import type { Connection, MiAuthReturn as Data } from "../pagedata.gen";
import { PermissionProblems } from "../permissions";
import { Unrevoked } from "../Unrevoked";

/** What a server has sent back: where mikao takes it, and what it is. */
interface Approval {
  path: "/me/miauth/complete" | "/me/oauth/complete";
  body: Record<string, string>;
}

const storedSession = "mikao:miauth";
const storedOAuth = "mikao:oauth";

const ofSession = (session: string): Approval => ({
  path: "/me/miauth/complete",
  body: { session },
});
const ofOAuth = (query: string): Approval => ({
  path: "/me/oauth/complete",
  body: Object.fromEntries(
    ["app", "state", "code"].map((name) => [
      name,
      new URLSearchParams(query).get(name) ?? "",
    ]),
  ),
});

/**
 * Takes what the server has added out of the URL. Whoever knows the session
 * of MiAuth can collect the access token, so it must not stay in the
 * history, and what comes by OAuth is nobody's business either. This tab
 * keeps it while the reader logs in or loads the page again.
 */
function takeApproval(): Approval | "refused" | null {
  const { search } = location;
  const query = new URLSearchParams(search);
  if (search) history.replaceState(null, "", location.pathname);
  const session = query.get("session");
  if (query.has("error")) {
    forgetApproval();
    return "refused";
  }
  try {
    if (session || query.has("code")) {
      forgetApproval(); // Of another server.
      sessionStorage.setItem(
        session ? storedSession : storedOAuth,
        session || search,
      );
    }
    const kept = sessionStorage.getItem(storedOAuth);
    if (kept) return ofOAuth(kept);
    const keptSession = sessionStorage.getItem(storedSession);
    return keptSession ? ofSession(keptSession) : null;
  } catch {
    // The browser keeps nothing.
    if (session) return ofSession(session);
    return query.has("code") ? ofOAuth(search) : null;
  }
}

function forgetApproval() {
  try {
    sessionStorage.removeItem(storedSession);
    sessionStorage.removeItem(storedOAuth);
  } catch {
    // Then there is none.
  }
}

type Result = Connection & { oldKeyRevoked: boolean };

/**
 * Where the server sends the browser. Another site can do that too, so
 * nothing happens before the reader says so; docs/design section 4.
 */
export function MiAuthReturn({ data }: { data: Data }) {
  const { reload } = useNavigate();
  const [approval, setApproval] = useState<Approval | null>();
  const [result, setResult] = useState<Result>();
  const [failure, setFailure] = useState("");
  useEffect(() => {
    const taken = takeApproval();
    if (taken === "refused") {
      setFailure("You have not approved mikao on your server.");
      setApproval(null);
    } else setApproval(taken);
  }, []);

  async function complete() {
    if (!approval) return;
    try {
      setResult(await send<Result>("POST", approval.path, approval.body));
    } catch (error) {
      // These come before mikao has used the approval. After any other
      // failure it is no longer of use.
      const again = ["not_logged_in", "unreachable"];
      if (!(error instanceof ApiError) || again.includes(error.code)) {
        throw error;
      }
      setFailure(error.message);
    }
    forgetApproval();
    reload(); // For the accounts in the header.
  }

  if (result) return <Connected result={result} />;
  return (
    <>
      <h1>Connect an account</h1>
      {approval && !failure && data.user && (
        <>
          <p>
            Your server has sent you back. The account that you chose there will
            be connected to <strong>{data.user}</strong> on mikao.
          </p>
          <ActionButton className="main-button" action={complete}>
            <Plug />
            Connect the account
          </ActionButton>
        </>
      )}
      {approval && !failure && !data.user && (
        <p>
          You are not logged in any more.{" "}
          <Link href="/login?next=/settings/connections/miauth">Log in</Link> to
          connect the account.
        </p>
      )}
      {failure && (
        <p className="problem" role="alert">
          {failure}
        </p>
      )}
      {approval === null && !failure && (
        <p>There is nothing to connect here.</p>
      )}
      {(approval === null || failure) && (
        <p>
          <Link className="button" href="/settings/connections">
            <Plug />
            Go to your connections
          </Link>
        </p>
      )}
    </>
  );
}

function Connected({ result }: { result: Result }) {
  return (
    <>
      <h1>{result.account} is connected</h1>
      <PermissionProblems {...result.permissions} software={result.software} />
      {!result.oldKeyRevoked && <Unrevoked connection={result} />}
      <p className="actions">
        <Link
          className="button main-button"
          href={`${accountPath({ address: result.account })}/home`}
        >
          <House />
          Open the account
        </Link>
        <Link className="button" href="/settings/connections">
          <Plug />
          Go to your connections
        </Link>
      </p>
    </>
  );
}
