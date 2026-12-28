import { useEffect, useState } from "react";

import { accountPath } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton } from "../Form";
import { Link, useNavigate } from "../Link";
import type { Connection, MiAuthReturn as Data } from "../pagedata.gen";
import { PermissionProblems } from "../permissions";
import { Unrevoked } from "../Unrevoked";

const stored = "mikao:miauth";

/**
 * Takes the MiAuth session out of the URL. Whoever knows it can collect
 * the access token, so it must not stay in the history. This tab keeps it
 * while the reader logs in or loads the page again.
 */
function takeSession(): string | null {
  const fromUrl = new URLSearchParams(location.search).get("session");
  if (location.search) history.replaceState(null, "", location.pathname);
  try {
    if (fromUrl) sessionStorage.setItem(stored, fromUrl);
    return fromUrl ?? sessionStorage.getItem(stored);
  } catch {
    return fromUrl; // The browser keeps nothing.
  }
}

function forgetSession() {
  try {
    sessionStorage.removeItem(stored);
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
  const [session, setSession] = useState<string | null>();
  const [result, setResult] = useState<Result>();
  const [failure, setFailure] = useState("");
  useEffect(() => setSession(takeSession()), []);

  async function complete() {
    try {
      setResult(await send<Result>("POST", "/me/miauth/complete", { session }));
    } catch (error) {
      // These come before mikao has used the session. After any other
      // failure it is no longer of use.
      const again = ["not_logged_in", "unreachable"];
      if (!(error instanceof ApiError) || again.includes(error.code)) {
        throw error;
      }
      setFailure(error.message);
    }
    forgetSession();
    reload(); // For the accounts in the header.
  }

  if (result) return <Connected result={result} />;
  return (
    <>
      <h1>Connect an account</h1>
      {session && !failure && data.user && (
        <>
          <p>
            Your server has sent you back. The account that you chose there will
            be connected to <strong>{data.user}</strong> on mikao.
          </p>
          <ActionButton action={complete}>Connect the account</ActionButton>
        </>
      )}
      {session && !failure && !data.user && (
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
      {session === null && <p>There is nothing to connect here.</p>}
      {(session === null || failure) && (
        <p>
          <Link href="/settings/connections">Go to your connections</Link>
        </p>
      )}
    </>
  );
}

function Connected({ result }: { result: Result }) {
  return (
    <>
      <h1>{result.account} is connected</h1>
      <PermissionProblems {...result.permissions} />
      {!result.oldKeyRevoked && <Unrevoked connection={result} />}
      <ul>
        <li>
          <Link href={`${accountPath({ address: result.account })}/home`}>
            Open the account
          </Link>
        </li>
        <li>
          <Link href="/settings/connections">Go to your connections</Link>
        </li>
      </ul>
    </>
  );
}
