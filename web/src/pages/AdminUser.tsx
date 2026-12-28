import { useState } from "react";

import { Administration } from "../Administration";
import { send } from "../api";
import { ActionButton, ConfirmButton, Field, Form, RoleField } from "../Form";
import {
  GeneratedPassword,
  type UserWithPassword,
  useGeneratedPassword,
} from "../GeneratedPassword";
import { Link, useNavigate } from "../Link";
import type { AdminUser as Data, Role } from "../pagedata.gen";
import { Time } from "../Time";

export function AdminUser({ data }: { data: Data }) {
  const { user, self, manage, resetPassword, roles } = data;
  return (
    <Administration section="/admin/users">
      <h1>{user.name}</h1>
      <dl>
        <dt>Role</dt>
        <dd>{user.role}</dd>
        <dt>State</dt>
        <dd>{user.disabled ? "disabled" : "enabled"}</dd>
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
      {manage && <Rename data={data} />}
      {roles.length > 0 && <ChangeRole data={data} />}
      {resetPassword && <ResetPassword data={data} />}
      {manage && <Access data={data} />}
    </Administration>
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
      <h2>Name</h2>
      <Form
        label="Rename"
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
      <h2>Role</h2>
      <div className="actions">
        <RoleField
          label="New role"
          roles={roles}
          value={role}
          onChange={setChosen}
        />
        <ConfirmButton
          label="Change role"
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
  const [answer, setAnswer] = useGeneratedPassword();
  return (
    <section>
      <h2>Password</h2>
      <ConfirmButton
        label="Reset password"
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
      </ConfirmButton>
      <div role="status">
        {/* The name as it is now, should it change afterwards. */}
        {answer && <GeneratedPassword {...answer} name={name} />}
      </div>
    </section>
  );
}

function Access({ data }: { data: Data }) {
  const { user, self } = data;
  const { leave, navigate, reload } = useNavigate();
  const ended = useSessionsEnded(data);
  return (
    <section>
      <h2>Access</h2>
      <div className="actions">
        {user.disabled ? (
          <ActionButton
            action={async () => {
              await send("POST", `${pathOf(data)}/enable`);
              reload();
            }}
          >
            Enable
          </ActionButton>
        ) : (
          <ConfirmButton
            label="Disable"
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
          question={`Delete ${user.name} for good?`}
          action={() => send("DELETE", pathOf(data))}
          done={() => (self ? leave("/") : navigate("/admin/users"))}
        >
          <p>This cannot be undone. The audit log keeps the name.</p>
          <OwnSession {...data} />
        </ConfirmButton>
      </div>
    </section>
  );
}
