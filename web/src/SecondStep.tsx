import {
  ChevronDown,
  ChevronRight,
  Lock,
  Power,
  RotateCcw,
  ShieldCheck,
  Smartphone,
  X,
} from "lucide-react";
import { useState } from "react";

import { send } from "./api";
import { CodeField, Field, Form, OwnName } from "./Form";
import { useNavigate } from "./Link";
import type { TOTP } from "./pagedata.gen";
import { QrCode } from "./QrCode";
import { useSecret } from "./useSecret";

/** With so many recovery codes or fewer, it is time for new ones. */
export const fewCodes = 3;

export const codesLeft = (n: number) =>
  n === 1 ? "1 recovery code" : `${n || "no"} recovery codes`;

/** What the app needs, with the password that turning it on takes again. */
interface Setup {
  secret: string;
  uri: string;
  current: FormDataEntryValue | null;
}

interface RecoveryCodes {
  recoveryCodes: string[];
}

interface Props {
  name: string;
  state: TOTP;
}

/** The part of the settings about the second login step. */
export function SecondStep({ name, state }: Props) {
  const { reload } = useNavigate();
  const [setup, setSetup] = useSecret<Setup>();
  const [codes, setCodes] = useSecret<string[]>();
  const [said, setSaid] = useState("");

  const password = (
    <>
      <OwnName name={name} />
      <Field
        label="Your password"
        icon={<Lock />}
        name="current"
        type="password"
        autoComplete="current-password"
      />
    </>
  );

  function show(answer: RecoveryCodes, message: string) {
    setCodes(answer.recoveryCodes);
    setSaid(message);
    reload();
  }

  return (
    <section>
      <h2>
        <ShieldCheck />
        Second login step
      </h2>
      <p role="status">{said}</p>
      {codes && <Codes codes={codes} />}
      {state.on ? (
        <>
          <State state={state} />
          <details className="fold">
            <summary>
              Make new recovery codes
              <ChevronDown />
            </summary>
            <p>The ones you have now stop working.</p>
            <Form
              label="Make new codes"
              icon={<RotateCcw />}
              submit={async (values, form) => {
                setCodes(undefined);
                setSaid("");
                const answer = await send<RecoveryCodes>(
                  "POST",
                  "/me/recovery-codes",
                  { current: values.get("current"), code: values.get("code") },
                );
                form.reset();
                show(answer, "You have new recovery codes.");
              }}
            >
              {password}
              <CodeField />
            </Form>
          </details>
          <details className="fold">
            <summary>
              Turn the second login step off
              <ChevronDown />
            </summary>
            <p>
              Your password alone is enough then. All your other sessions end.
            </p>
            <Form
              label="Turn off"
              icon={<Power />}
              submit={async (values) => {
                await send("POST", "/me/totp/disable", {
                  current: values.get("current"),
                  code: values.get("code"),
                });
                setCodes(undefined);
                setSaid("The second login step is off.");
                reload();
              }}
            >
              {password}
              <CodeField />
            </Form>
          </details>
        </>
      ) : setup ? (
        <>
          <SetupSteps name={name} setup={setup} />
          <Form
            label="Turn on"
            icon={<Power />}
            submit={async (values) => {
              const answer = await send<RecoveryCodes>("PUT", "/me/totp", {
                current: setup.current,
                secret: setup.secret,
                code: values.get("code"),
              });
              setSetup(undefined);
              show(
                answer,
                "The second login step is on. All your other sessions have ended.",
              );
            }}
          >
            <Field
              label="Code from the app"
              icon={<Smartphone />}
              name="code"
              autoComplete="one-time-code"
              inputMode="numeric"
              hint="Nothing changes before you have entered a code that fits."
            />
          </Form>
          <p>
            <button type="button" onClick={() => setSetup(undefined)}>
              <X />
              Cancel
            </button>
          </p>
        </>
      ) : (
        !codes && (
          <>
            <p>
              It is off. If you turn it on, a login also takes a code from an
              authenticator app on your phone, so that nobody gets in with your
              password alone.
            </p>
            <details className="fold">
              <summary>
                Set it up
                <ChevronDown />
              </summary>
              <Form
                label="Continue"
                icon={<ChevronRight />}
                submit={async (values) => {
                  setSaid("");
                  const current = values.get("current");
                  const made = await send<Omit<Setup, "current">>(
                    "POST",
                    "/me/totp/secret",
                    { current },
                  );
                  setSetup({ ...made, current });
                }}
              >
                {password}
              </Form>
            </details>
          </>
        )
      )}
    </section>
  );
}

function State({ state }: { state: TOTP }) {
  const { secretLost, recoveryCodes } = state;
  return (
    <>
      <p>
        It is on. You have {codesLeft(recoveryCodes)} left, for when you do not
        have your app.
      </p>
      {secretLost && (
        <p className="problem">
          mikao has lost what it shares with your app, so its codes do not work
          any more. Turn the second login step off with a recovery code, then
          set it up again. Without a recovery code, ask an administrator.
        </p>
      )}
      {!secretLost && recoveryCodes <= fewCodes && (
        <p className="problem">
          These are few. Make new ones, or you cannot log in if you lose your
          app.
        </p>
      )}
    </>
  );
}

function SetupSteps({ name, setup }: { name: string; setup: Setup }) {
  return (
    <>
      <p>
        Scan this with an authenticator app, and enter the code that it shows
        for {name}.
      </p>
      <QrCode text={setup.uri} label="QR code for your authenticator app" />
      <p>
        Or type this key into the app, for codes that go by the time:
        <br />
        <code className="secret">{inGroups(setup.secret)}</code>
      </p>
    </>
  );
}

const inGroups = (secret: string) =>
  secret.match(/.{1,4}/g)?.join(" ") ?? secret;

function Codes({ codes }: { codes: string[] }) {
  return (
    <div className="notice">
      <p>
        <strong>Keep these recovery codes in a safe place</strong>, but not only
        on the phone with the app. Each lets you log in once without the app.
        They are not shown again.
      </p>
      <pre className="secret">{codes.join("\n")}</pre>
    </div>
  );
}
