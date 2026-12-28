import { External } from "./notes/External";
import { webUrl } from "./notes/url";
import type { Connection } from "./pagedata.gen";

interface Props {
  connection: Pick<Connection, "account" | "server">;
  /** Who has to revoke it, if not the reader. */
  by?: string;
}

/** Warns of an access token that mikao no longer has, but others might. */
export function Unrevoked({ connection: { account, server }, by }: Props) {
  const tokens = webUrl(`${server}/settings/apps`);
  return (
    <p className="problem">
      The old access token of {account} could not be revoked and may still be
      valid. {by ?? "You"} can revoke it in{" "}
      {tokens ? (
        <External url={tokens}>the settings of the server</External>
      ) : (
        "the settings of the server"
      )}
      .
    </p>
  );
}
