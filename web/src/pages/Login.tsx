import {
  ChevronRight,
  KeyRound,
  LogIn,
  Settings,
  UserRound,
} from "lucide-react";
import { useEffect, useState } from "react";

import { ApiError, send } from "../api";
import { ActionButton, CodeField, Field, Form } from "../Form";
import { useNavigate } from "../Link";
import type { Login as Data } from "../pagedata.gen";
import { codesLeft, fewCodes } from "../SecondStep";

export function Login({ data }: { data: Data }) {
  const { leave } = useNavigate();
  const [insecure, setInsecure] = useState(false);
  // The name for which mikao has asked for a code.
  const [codeFor, setCodeFor] = useState<string>();
  const withCode = codeFor !== undefined;
  const [left, setLeft] = useState<number>();
  useEffect(() => setInsecure(window.isSecureContext === false), []);
  if (left !== undefined) return <FewCodes left={left} next={data.next} />;
  return (
    <>
      <h1>Log in</h1>
      {insecure && (
        <p className="problem" role="alert">
          Your browser will not stay logged in, since this connection is not
          encrypted. mikao has to be reached over HTTPS.
        </p>
      )}
      <Form
        label="Log in"
        icon={<LogIn />}
        submit={async (values) => {
          let answer: { recoveryCodesLeft: number } | undefined;
          try {
            answer = await send("POST", "/login", {
              name: values.get("name"),
              password: values.get("password"),
              ...(withCode && { code: values.get("code") }),
            });
          } catch (error) {
            const first = !withCode && error instanceof ApiError;
            if (!first || error.code !== "code_required") throw error;
            setCodeFor(String(values.get("name")));
            return;
          }
          if (answer && answer.recoveryCodesLeft <= fewCodes) {
            setLeft(answer.recoveryCodesLeft);
            return;
          }
          // A document, so that nothing of before the login is left.
          leave(data.next);
        }}
      >
        <Field
          label="Name"
          name="name"
          icon={<UserRound />}
          autoComplete="username"
          onChange={({ target }) => {
            // Somebody else may need none.
            if (target.value !== codeFor) setCodeFor(undefined);
          }}
        />
        <Field
          label="Password"
          name="password"
          icon={<KeyRound />}
          type="password"
          autoComplete="current-password"
        />
        {/* mikao asks for it once the password is right. */}
        {withCode && <CodeField focused />}
      </Form>
    </>
  );
}

const focus = (element: HTMLElement | null) => element?.focus();

/** Comes after a login that has used one of the last recovery codes. */
function FewCodes({ left, next }: { left: number; next: string }) {
  const { leave } = useNavigate();
  return (
    <section ref={focus} tabIndex={-1} aria-labelledby="few">
      <h1 id="few">You are logged in</h1>
      <p>
        You have {codesLeft(left)} left. Make new ones in your settings, or you
        cannot log in if you lose your app.
      </p>
      <div className="actions">
        <ActionButton action={async () => leave("/settings/account")}>
          <Settings />
          Go to the settings
        </ActionButton>
        <ActionButton action={async () => leave(next)}>
          Continue
          <ChevronRight />
        </ActionButton>
      </div>
    </section>
  );
}
