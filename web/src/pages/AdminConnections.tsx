import { type ReactNode, useState } from "react";

import { Administration } from "../Administration";
import { send } from "../api";
import { ActionButton, ConfirmButton } from "../Form";
import { Link, useNavigate } from "../Link";
import type {
  Connection,
  AdminConnections as Data,
  ManagedConnection,
} from "../pagedata.gen";
import { Time } from "../Time";
import { Unrevoked } from "../Unrevoked";

type Removed = Pick<Connection, "account" | "server" | "software"> & {
  keyRevoked: boolean;
};

type Tell = (notice: ReactNode) => void;

export function AdminConnections({ data }: { data: Data }) {
  const { owner, connections, next } = data;
  const { reload } = useNavigate();
  const [notice, setNotice] = useState<ReactNode>();
  const tell: Tell = (text) => {
    setNotice(text);
    reload();
  };
  const following = new URLSearchParams({
    ...(owner && { owner: owner.id }),
    after: next ?? "",
  });
  return (
    <Administration section="/admin/connections">
      <h1>{owner ? `Connections of ${owner.name}` : "Connections"}</h1>
      <p>
        These Misskey accounts are connected to mikao. You can neither read nor
        post with them.
      </p>
      {owner && (
        <p>
          <Link href="/admin/connections">Connections of all users</Link>
        </p>
      )}
      <div role="status">{notice}</div>
      {connections.length === 0 ? (
        <p>There are none here.</p>
      ) : (
        <div className="table">
          <table>
            <thead>
              <tr>
                <th scope="col">User</th>
                <th scope="col">Account</th>
                <th scope="col">State</th>
                <th scope="col">Connected</th>
                <th scope="col">Checked</th>
                <th scope="col">Actions</th>
              </tr>
            </thead>
            <tbody>
              {connections.map((connection) => (
                <tr key={connection.id}>
                  <td>{connection.owner}</td>
                  <td>{connection.account}</td>
                  <td>{describe(connection)}</td>
                  <td>
                    <Time value={connection.createdAt} />
                  </td>
                  <td>
                    <Time value={connection.checkedAt} />
                  </td>
                  <td>
                    {connection.own ? (
                      <Link href="/settings/connections">Your own</Link>
                    ) : (
                      <Actions connection={connection} tell={tell} />
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {next !== null && (
        <p>
          <Link href={`/admin/connections?${following}`}>More connections</Link>
        </p>
      )}
    </Administration>
  );
}

function describe({ state, disabledBy }: ManagedConnection): string {
  if (disabledBy === "administrator") return "disabled by an administrator";
  if (disabledBy === "owner") return "disabled by the user";
  return state === "invalid" ? "needs a new key" : state;
}

function Actions({
  connection,
  tell,
}: {
  connection: ManagedConnection;
  tell: Tell;
}) {
  const { account, owner } = connection;
  const path = `/admin/connections/${connection.id}`;
  const what = `${account} of ${owner}`;
  return (
    <div className="actions">
      {connection.disabledBy === "administrator" ? (
        <ActionButton
          title={`Enable ${what}`}
          action={async () => {
            await send("POST", `${path}/enable`);
            tell(`${what} is no longer disabled by an administrator.`);
          }}
        >
          Enable
        </ActionButton>
      ) : (
        <ActionButton
          title={`Disable ${what}`}
          action={async () => {
            await send("POST", `${path}/disable`);
            tell(`${what} is disabled.`);
          }}
        >
          Disable
        </ActionButton>
      )}
      <ConfirmButton
        label="Remove"
        question={`Remove ${what}?`}
        action={async () => {
          const gone = await send<Removed>("DELETE", path);
          tell(
            <>
              <p>{what} is removed.</p>
              {!gone.keyRevoked && <Unrevoked connection={gone} by={owner} />}
            </>,
          );
        }}
      >
        <p>
          mikao asks the server to revoke the access token, and deletes the
          posts that {owner} has scheduled with the account. Some servers do not
          let mikao revoke tokens: then it stays valid until {owner} deletes it
          there. They can connect the account again; if they must not, disable
          it instead.
        </p>
      </ConfirmButton>
    </div>
  );
}
