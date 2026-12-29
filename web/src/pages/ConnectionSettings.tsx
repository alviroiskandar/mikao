import {
  ChevronDown,
  ChevronRight,
  CircleAlert,
  Clock,
  ExternalLink,
  KeyRound,
  Plug,
  Power,
  RefreshCw,
  Save,
  Server,
  ShieldCheck,
  Unplug,
} from "lucide-react";
import { type ReactNode, useState } from "react";
import { accountPath, explain, hueOf, useAccounts } from "../accounts";
import { send, sendAs } from "../api";
import {
  ActionButton,
  Confirmation,
  ConfirmButton,
  Field,
  Form,
} from "../Form";
import { Name } from "../frame/AccountSwitcher";
import { Link, useNavigate } from "../Link";
import { aboutWritingPosts } from "../NeedsApproval";
import type { Connection, ConnectionSettings as Data } from "../pagedata.gen";
import { PermissionProblems, permissions } from "../permissions";
import { Time } from "../Time";
import { type KeyEnd, TokenStays, Unrevoked } from "../Unrevoked";

/** Tells what has been done, after the page has been loaded again. */
type Tell = (notice: ReactNode) => void;

export function ConnectionSettings({ data }: { data: Data }) {
  const { reload } = useNavigate();
  const { all } = useAccounts();
  // Kept here: the connection it is about may be gone from the list.
  const [notice, setNotice] = useState<ReactNode>();
  const tell: Tell = (text) => {
    setNotice(text);
    reload();
  };
  return (
    <>
      <h1>Your connections</h1>
      <div role="status">{notice}</div>
      {data.connections.length === 0 && (
        <div className="nothing">
          <Plug />
          <p>You have no accounts here yet.</p>
        </div>
      )}
      {data.connections.map((connection) => (
        <Item key={connection.id} connection={connection} tell={tell} />
      ))}
      {all.some(({ can }) => can.live) && (
        <p className="muted">
          While you look at a page of an account on a Misskey server, others can
          see it as online, unless you hide that in the settings of its server.
        </p>
      )}
      {data.next !== null && (
        <p>
          <Link
            className="button"
            href={`/settings/connections?after=${data.next}`}
          >
            More connections
            <ChevronRight />
          </Link>
        </p>
      )}
      {!data.open ? (
        <p>No further accounts may be connected at the moment.</p>
      ) : data.limitReached !== null ? (
        <p>
          Each user may connect {data.limitReached}{" "}
          {data.limitReached === 1 ? "account" : "accounts"} here. Remove one to
          connect another.
        </p>
      ) : (
        <Connect tell={tell} />
      )}
    </>
  );
}

function Item({ connection, tell }: { connection: Connection; tell: Tell }) {
  const { account, state, disabledBy } = connection;
  const { all } = useAccounts();
  const address = { address: account };
  // Nothing but waiting helps then.
  const locked = disabledBy === "administrator";
  const shown = shownBy(connection);
  return (
    <section
      className={`connection ${hueOf(connection, all)}`}
      aria-label={account}
    >
      <h2>
        <Link href={`${accountPath(address)}/home`}>
          <Name
            account={{ ...connection, address: account, scheduledProblems: 0 }}
          />
        </Link>
      </h2>
      <div className="connection-body">
        {state !== "active" && (
          <p className="problem with-sign">
            <CircleAlert />
            <span>{explain(state, disabledBy)}</span>
          </p>
        )}
        <PermissionProblems
          {...connection.permissions}
          software={connection.software}
        />
        {lacksApproval(connection) && state === "active" && (
          <p className="notice with-sign">
            <ShieldCheck />
            <span>
              mikao did not need this when you connected the account. Approve
              mikao again on {connection.host} to allow it. The connection stays
              as it is, and until then everything else works as before.
            </span>
          </p>
        )}
        <p className="facts">
          <span>
            <Clock />
            <span>
              Connected <Time value={connection.createdAt} />, checked{" "}
              <Time value={connection.checkedAt} />
            </span>
          </span>
        </p>
        {!locked && (
          <>
            <div className="actions">
              {state !== "disabled" && (
                <ActionButton
                  title={`Check ${account}`}
                  action={async () => {
                    const now = await sendAs<Connection>(
                      shown,
                      "POST",
                      "/check",
                    );
                    tell(
                      now.state === "active"
                        ? `The server accepts the access token of ${account}.`
                        : `${account} cannot be used.`,
                    );
                  }}
                >
                  <RefreshCw />
                  Check
                </ActionButton>
              )}
              {state === "disabled" ? (
                <ActionButton
                  title={`Enable ${account}`}
                  action={async () => {
                    await sendAs(shown, "POST", "/enable");
                    tell(`${account} is enabled.`);
                  }}
                >
                  <Power />
                  Enable
                </ActionButton>
              ) : (
                <ActionButton
                  title={`Disable ${account}`}
                  action={async () => {
                    await sendAs(shown, "POST", "/disable");
                    tell(`${account} is disabled.`);
                  }}
                >
                  <Power />
                  Disable
                </ActionButton>
              )}
              <Remove connection={connection} tell={tell} />
            </div>
            <ReplaceKey connection={connection} tell={tell} />
          </>
        )}
      </div>
    </section>
  );
}

const shownBy = ({ id, account }: Connection) => ({ id, address: account });

/** On these servers mikao has what it asked for, and can ask for more. */
const lacksApproval = ({ software, permissions }: Connection) =>
  software === "mastodon" && permissions.missing.length > 0;

function Remove({ connection, tell }: { connection: Connection; tell: Tell }) {
  const { account } = connection;
  return (
    <ConfirmButton
      label="Remove"
      icon={<Unplug />}
      destroys
      question={`Remove ${account}?`}
      action={async () => {
        const gone = await sendAs<Connection & { keyRevoked: boolean }>(
          shownBy(connection),
          "DELETE",
          "",
        );
        tell(
          <>
            <p>{account} is removed.</p>
            {!gone.keyRevoked && <Unrevoked connection={gone} />}
          </>,
        );
      }}
    >
      <p>
        mikao forgets the account and asks its server to revoke the access
        token. Some servers do not allow that: then the token stays valid until
        you delete it there. Its scheduled posts are deleted and never sent. The
        account itself stays as it is.
      </p>
    </ConfirmButton>
  );
}

/** Sends the browser to the server, which sends it back afterwards. */
async function beginMiAuth(
  leave: (href: string) => void,
  begun: Promise<{ url: string }>,
) {
  leave((await begun).url);
}

function ReplaceKey({
  connection,
  tell,
}: {
  connection: Connection;
  tell: Tell;
}) {
  const { leave } = useNavigate();
  const { account, host } = connection;
  return (
    // Open where it is what helps.
    <details
      className="fold"
      open={connection.state === "invalid" || lacksApproval(connection)}
    >
      <summary>
        <KeyRound />
        Replace the access token
        <ChevronDown />
      </summary>
      <p>
        mikao asks the server to revoke the old one. Some servers do not allow
        that: then it stays valid until you delete it there.
      </p>
      <p>
        <ActionButton
          title={`Approve mikao again for ${account}`}
          action={() =>
            beginMiAuth(leave, sendAs(shownBy(connection), "POST", "/miauth"))
          }
        >
          <ShieldCheck />
          Approve mikao again on {host}
        </ActionButton>
      </p>
      {connection.software === "mastodon" && (
        <p className="muted">{aboutWritingPosts}</p>
      )}
      {/* mikao could not revoke a token there that it has not got itself. */}
      {connection.software !== "mastodon" && (
        <Form
          label="Use this token"
          icon={<Save />}
          submit={async (values, form) => {
            const now = await sendAs<Connection & { oldKeyRevoked: boolean }>(
              shownBy(connection),
              "PUT",
              "/key",
              { key: values.get("key") },
            );
            form.reset();
            tell(
              <>
                <p>{account} has a new access token.</p>
                {!now.oldKeyRevoked && <Unrevoked connection={now} />}
              </>,
            );
          }}
        >
          <TokenField label="Or enter another access token of this account" />
        </Form>
      )}
    </details>
  );
}

/** What to do on a server, once the reader knows what becomes of tokens. */
interface Pending {
  end: KeyEnd;
  label: string;
  go: () => Promise<void>;
}

function Connect({ tell }: { tell: Tell }) {
  const { leave } = useNavigate();
  const [pending, setPending] = useState<Pending | null>(null);
  /** Goes on at once if the server lets mikao revoke tokens, or asks. */
  const connect = async (
    server: FormDataEntryValue | null,
    label: string,
    go: () => Promise<void>,
  ) => {
    const { keyEnd } = await send<{ keyEnd: KeyEnd }>(
      "POST",
      "/me/connections/server",
      { server },
    );
    if (keyEnd === "revocable") await go();
    else setPending({ end: keyEnd, label, go });
  };
  return (
    <section>
      {pending && (
        <Confirmation
          label={pending.label}
          question="Connect an account on this server?"
          action={pending.go}
          closed={() => setPending(null)}
        >
          <TokenStays end={pending.end} />
        </Confirmation>
      )}
      <h2>
        <Plug />
        Connect an account
      </h2>
      <p>
        Your server asks you whether mikao may use the account, and then sends
        you back here.
      </p>
      <Form
        label="Continue on the server"
        icon={<ExternalLink />}
        submit={(values) => {
          const server = values.get("server");
          return connect(server, "Continue on the server", () =>
            beginMiAuth(leave, send("POST", "/me/miauth", { server })),
          );
        }}
      >
        <Field
          label="Server"
          icon={<Server />}
          name="server"
          autoComplete="off"
          hint="The address of its web pages, such as misskey.example or mastodon.example. The names of its users can end in another one."
        />
      </Form>
      <p className="muted">
        With accounts on Mastodon servers, mikao can read, follow and show
        notifications, but not post so far. {aboutWritingPosts}
      </p>
      <details className="fold">
        <summary>
          <KeyRound />
          Enter an access token instead
          <ChevronDown />
        </summary>
        <p>
          Make one in the settings of Misskey, under Service integration, with
          these permissions:
        </p>
        <p>
          <small>{permissions.join(", ")}</small>
        </p>
        <Form
          label="Connect"
          icon={<Plug />}
          submit={(values, form) => {
            const server = values.get("server");
            return connect(server, "Connect", async () => {
              const { account } = await send<Connection>(
                "POST",
                "/me/connections",
                { server, key: values.get("key") },
              );
              form.reset();
              tell(`${account} is connected.`);
            });
          }}
        >
          <ServerField />
          <TokenField label="Access token" />
        </Form>
      </details>
    </section>
  );
}

const ServerField = () => (
  <Field
    label="Misskey server"
    icon={<Server />}
    name="server"
    autoComplete="off"
    hint="Such as misskey.example"
  />
);

const TokenField = ({ label }: { label: string }) => (
  <Field
    label={label}
    icon={<KeyRound />}
    name="key"
    type="password"
    autoComplete="off"
  />
);
