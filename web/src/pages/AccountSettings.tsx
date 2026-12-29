import {
  KeyRound,
  Laptop,
  Lock,
  LogOut,
  MonitorSmartphone,
  Plug,
  Save,
  Smartphone,
} from "lucide-react";
import { useState } from "react";

import { ApiError, send } from "../api";
import { ActionButton, CodeField, Field, Form, OwnName } from "../Form";
import { Link, useNavigate } from "../Link";
import type { AccountSettings as Data, Session } from "../pagedata.gen";
import { SecondStep } from "../SecondStep";
import { Time } from "../Time";

export function AccountSettings({ data }: { data: Data }) {
  return (
    <>
      <h1>Settings of {data.name}</h1>
      <p>
        <Link className="button" href="/settings/connections">
          <Plug />
          Your connected accounts
        </Link>
      </p>
      <Password name={data.name} withCode={data.totp.on} />
      <SecondStep name={data.name} state={data.totp} />
      <Sessions sessions={data.sessions} />
    </>
  );
}

function Password({ name, withCode }: { name: string; withCode: boolean }) {
  const { reload } = useNavigate();
  const [changed, setChanged] = useState(false);
  return (
    <section>
      <h2>
        <KeyRound />
        Password
      </h2>
      <Form
        label="Change password"
        icon={<Save />}
        submit={async (values, form) => {
          setChanged(false);
          if (values.get("password") !== values.get("repeated")) {
            throw new ApiError("invalid", "The new passwords differ.");
          }
          await send("PUT", "/me/password", {
            current: values.get("current"),
            password: values.get("password"),
            ...(withCode && { code: values.get("code") }),
          });
          form.reset();
          setChanged(true);
          reload();
        }}
      >
        <OwnName name={name} />
        <Field
          label="Current password"
          icon={<Lock />}
          name="current"
          type="password"
          autoComplete="current-password"
        />
        <Field
          label="New password"
          icon={<KeyRound />}
          name="password"
          type="password"
          autoComplete="new-password"
          hint="At least 15 characters. Several words are easy to remember."
        />
        <Field
          label="New password again"
          icon={<KeyRound />}
          name="repeated"
          type="password"
          autoComplete="new-password"
        />
        {withCode && <CodeField />}
      </Form>
      <p role="status">
        {changed &&
          "The password is changed. All your other sessions have ended."}
      </p>
    </section>
  );
}

function Sessions({ sessions }: { sessions: Session[] }) {
  const { reload } = useNavigate();
  return (
    <section>
      <h2>
        <MonitorSmartphone />
        Sessions
      </h2>
      <p>These browsers are logged in as you.</p>
      <ul className="sessions">
        {sessions.map((session) => {
          const browser = describe(session.userAgent);
          const Device = /Mobile|Android|iPhone/.test(session.userAgent)
            ? Smartphone
            : Laptop;
          return (
            <li key={session.id}>
              <Device />
              <div>
                <strong title={session.userAgent}>{browser}</strong>
                {session.current && " (this one)"}
                <br />
                <small>
                  {session.address}, used <Time value={session.lastUsedAt} />,
                  logged in <Time value={session.createdAt} />
                </small>
              </div>
              {!session.current && (
                <ActionButton
                  title={`End the session of ${browser}, ${session.address}`}
                  action={async () => {
                    await send("DELETE", `/me/sessions/${session.id}`);
                    reload();
                  }}
                >
                  <LogOut />
                  End
                </ActionButton>
              )}
            </li>
          );
        })}
      </ul>
      {sessions.length > 1 && (
        <ActionButton
          action={async () => {
            await send("DELETE", "/me/sessions");
            reload();
          }}
        >
          <LogOut />
          End all other sessions
        </ActionButton>
      )}
    </section>
  );
}

// The first match counts: browsers name the ones they descend from too.
const browsers = [
  ["Edg", "Edge"],
  ["OPR", "Opera"],
  ["Firefox", "Firefox"],
  ["Chrome", "Chrome"],
  ["Safari", "Safari"],
] as const;
const systems = [
  ["Android", "Android"],
  ["iPhone", "iPhone"],
  ["iPad", "iPad"],
  ["Windows", "Windows"],
  ["Mac OS X", "macOS"],
  ["Linux", "Linux"],
] as const;

/** Names browser and system roughly, enough to tell sessions apart. */
function describe(userAgent: string): string {
  const find = (names: typeof browsers | typeof systems) =>
    names.find(([part]) => userAgent.includes(part))?.[1];
  const browser = find(browsers) ?? "Unknown browser";
  const system = find(systems);
  return system === undefined ? browser : `${browser} on ${system}`;
}
