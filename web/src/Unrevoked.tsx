import { External } from "./notes/External";
import { webUrl } from "./notes/url";
import type { Connection } from "./pagedata.gen";

/** What becomes of an access token on a server when mikao gives it up. */
export type KeyEnd = "revocable" | "stays" | "unsure";

/** Tells it before somebody hands over a token. */
export function TokenStays({ end }: { end: KeyEnd }) {
  return (
    <p>
      {end === "stays"
        ? "This server does not let mikao revoke access tokens. "
        : "This server does not say whether mikao can revoke access tokens there. "}
      If you remove the account from mikao or replace its token, the old one{" "}
      {end === "stays" ? "stays" : "may stay"} valid until you delete it in the
      settings of the server.
    </p>
  );
}

interface Props {
  connection: Pick<Connection, "account" | "server" | "software">;
  /** Who has to revoke it, if not the reader. */
  by?: string;
}

/** Warns of an access token that mikao no longer has, but others might. */
export function Unrevoked({ connection, by }: Props) {
  const { account, server, software } = connection;
  const path =
    software === "mastodon"
      ? "/oauth/authorized_applications"
      : "/settings/apps";
  const tokens = webUrl(server + path);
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
