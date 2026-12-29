import {
  KeyRound,
  Pencil,
  Plug,
  Power,
  RotateCcw,
  Save,
  ShieldCheck,
  Trash2,
  UserRoundCog,
  UsersRound,
} from "lucide-react";
import { useRef, useState } from "react";

import { send } from "../api";
import { ActionButton, ConfirmButton, Field, Form, RoleField } from "../Form";
import { GeneratedPassword, type UserWithPassword } from "../GeneratedPassword";
import { Link, useNavigate } from "../Link";
import type { AdminUser as Data, Role } from "../pagedata.gen";
import { Time } from "../Time";
import { useSecret } from "../useSecret";

export function AdminUser({ data }: { data: Data }) {
  const { user, self, manage, resetPassword, disableTotp, roles } = data;
  const [unrevoked, setUnrevoked] = useState<string[]>();
  if (unrevoked) return <Unrevoked name={user.name} accounts={unrevoked} />;
  return (
    <>
      <h1>{user.name}</h1>
      <dl>
        <dt>Role</dt>
        <dd>{user.role}</dd>
        <dt>State</dt>
        <dd>{user.disabled ? "disabled" : "enabled"}</dd>
        <dt>Second login step</dt>
        <dd>{user.totp ? "on" : "off"}</dd>
        <dt>Created</dt>
        <dd>
          <Time value={user.createdAt} exact />
        </dd>
      </dl>
      {self && (
        <p>
          This is you. Your password and sessions are in{" "}
          <Link href="/settings/account">your settings</Link>.
        </p>
      )}
      {manage && (
        <p>
          <Link
            className="button"
            href={
              self
                ? "/settings/connections"
                : `/admin/connections?owner=${user.id}`
            }
          >
            <Plug />
            Connected accounts
          </Link>
        </p>
      )}
      {manage && <Rename data={data} />}
      {roles.length > 0 && <ChangeRole data={data} />}
      {resetPassword && <ResetPassword data={data} />}
      {disableTotp && <DisableTotp data={data} />}
      {manage && <Access data={data} left={setUnrevoked} />}
    </>
  );
}

const pathOf = ({ user }: Data) => `/admin/users/${user.id}`;

/** Says what else happens if the readers do something to themselves. */
function OwnSession({ self }: Data) {
  return (
    self && (
      <p>
        <strong>This is your own user.</strong> You will be logged out.
      </p>
    )
  );
}

/** What to do after an action that ends the sessions of the user. */
function useSessionsEnded({ self }: Data) {
  const { leave, reload } = useNavigate();
  // The front page, since this one may no longer be theirs to see.
  return self ? () => leave("/") : reload;
}

function Rename({ data }: { data: Data }) {
  const { reload } = useNavigate();
  const [renamed, setRenamed] = useState(false);
  return (
    <section>
      <h2>
        <Pencil />
        Name
      </h2>
      <Form
        label="Rename"
        icon={<Save />}
        submit={async (values) => {
          setRenamed(false);
          await send("PUT", `${pathOf(data)}/name`, {
            name: values.get("name"),
          });
          setRenamed(true);
          reload();
        }}
      >
        <Field
          label="New name"
          name="name"
          autoComplete="off"
          defaultValue={data.user.name}
          hint="The user logs in with it from then on."
        />
      </Form>
      <p role="status">{renamed && "The name is changed."}</p>
    </section>
  );
}

function ChangeRole({ data }: { data: Data }) {
  const { user, roles } = data;
  const ended = useSessionsEnded(data);
  const [chosen, setChosen] = useState<Role>();
  // The role chosen last may be the one the user has now.
  const role =
    chosen !== undefined && roles.includes(chosen) ? chosen : roles[0];
  return (
    <section>
      <h2>
        <UserRoundCog />
        Role
      </h2>
      <div className="actions">
        <RoleField
          label="New role"
          roles={roles}
          value={role}
          onChange={setChosen}
        />
        <ConfirmButton
          label="Change role"
          icon={<Save />}
          question={`Change the role of ${user.name}?`}
          action={() => send("PUT", `${pathOf(data)}/role`, { role })}
          done={ended}
        >
          <p>
            {user.name} is now {user.role} and becomes {role}. All sessions of{" "}
            {user.name} end.
          </p>
          <OwnSession {...data} />
        </ConfirmButton>
      </div>
    </section>
  );
}

function ResetPassword({ data }: { data: Data }) {
  const { name } = data.user;
  const [answer, setAnswer] = useSecret<UserWithPassword>();
  return (
    <section>
      <h2>
        <KeyRound />
        Password
      </h2>
      <ConfirmButton
        label="Reset password"
        icon={<RotateCcw />}
        question={`Reset the password of ${name}?`}
        action={async () =>
          setAnswer(
            await send<UserWithPassword>(
              "POST",
              `${pathOf(data)}/reset-password`,
            ),
          )
        }
      >
        <p>
          mikao makes up a new one and shows it to you. The old one stops
          working, and all sessions of {name} end.
        </p>
        {data.user.totp && (
          <p>{name} still needs a code from an app for each login.</p>
        )}
      </ConfirmButton>
      <div role="status">
        {/* The name as it is now, should it change afterwards. */}
        {answer && <GeneratedPassword {...answer} name={name} />}
      </div>
    </section>
  );
}

function DisableTotp({ data }: { data: Data }) {
  const { name } = data.user;
  const { reload } = useNavigate();
  return (
    <section>
      <h2>
        <ShieldCheck />
        Second login step
      </h2>
      <ConfirmButton
        label="Turn off"
        icon={<Power />}
        destroys
        question={`Turn the second login step of ${name} off?`}
        action={() => send("POST", `${pathOf(data)}/disable-totp`)}
        done={reload}
      >
        <p>
          This is for users who have lost their app and their recovery codes.
          Make sure that it is really {name} who asks: from then on, the
          password alone is enough. All sessions of {name} end.
        </p>
      </ConfirmButton>
    </section>
  );
}

const focus = (element: HTMLElement | null) => element?.focus();

/** Takes the place of a deleted user whose access tokens may still work. */
function Unrevoked({ name, accounts }: { name: string; accounts: string[] }) {
  return (
    <section ref={focus} tabIndex={-1} aria-labelledby="unrevoked">
      <h1 id="unrevoked">{name} is deleted</h1>
      <p>
        These accounts were connected, and mikao could not revoke their access
        tokens. They may still be valid. Their user can revoke them in the
        settings of the servers.
      </p>
      <ul>
        {accounts.map((account) => (
          <li key={account}>{account}</li>
        ))}
      </ul>
      <p>
        <Link className="button" href="/admin/users">
          <UsersRound />
          Go to the list of users
        </Link>
      </p>
    </section>
  );
}

interface AccessProps {
  data: Data;
  /** Gets the accounts of a deleted user whose tokens may still work. */
  left: (accounts: string[]) => void;
}

function Access({ data, left }: AccessProps) {
  const unrevoked = useRef<string[]>(undefined);
  const { user, self } = data;
  const { leave, navigate, reload } = useNavigate();
  const ended = useSessionsEnded(data);
  return (
    <section>
      <h2>
        <Power />
        Access
      </h2>
      <div className="actions">
        {user.disabled ? (
          <ActionButton
            action={async () => {
              await send("POST", `${pathOf(data)}/enable`);
              reload();
            }}
          >
            <Power />
            Enable
          </ActionButton>
        ) : (
          <ConfirmButton
            label="Disable"
            icon={<Power />}
            question={`Disable ${user.name}?`}
            action={() => send("POST", `${pathOf(data)}/disable`)}
            done={ended}
          >
            <p>
              {user.name} can no longer log in, and all sessions of {user.name}{" "}
              end. An administrator can enable the user again.
            </p>
            <OwnSession {...data} />
          </ConfirmButton>
        )}
        <ConfirmButton
          label="Delete"
          icon={<Trash2 />}
          destroys
          question={`Delete ${user.name} for good?`}
          action={async () => {
            const answer = await send<
              { unrevokedAccounts: string[] } | undefined
            >("DELETE", pathOf(data));
            unrevoked.current = answer?.unrevokedAccounts;
          }}
          done={() => {
            if (unrevoked.current) left(unrevoked.current);
            else if (self) leave("/");
            else navigate("/admin/users");
          }}
        >
          <p>
            This cannot be undone. Connected accounts are removed as well, with
            their scheduled posts. Access tokens that a server does not let
            mikao revoke stay valid until {user.name} deletes them there. The
            audit log keeps the name.
          </p>
          <OwnSession {...data} />
        </ConfirmButton>
      </div>
    </section>
  );
}
