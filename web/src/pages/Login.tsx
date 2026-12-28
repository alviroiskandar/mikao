import { useEffect, useState } from "react";

import { send } from "../api";
import { Field, Form } from "../Form";
import { useNavigate } from "../Link";
import type { Login as Data } from "../pagedata.gen";

export function Login({ data }: { data: Data }) {
  const { leave } = useNavigate();
  const [insecure, setInsecure] = useState(false);
  useEffect(() => setInsecure(window.isSecureContext === false), []);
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
        submit={async (values) => {
          await send("POST", "/login", {
            name: values.get("name"),
            password: values.get("password"),
          });
          // A document, so that nothing of before the login is left.
          leave(data.next);
        }}
      >
        <Field label="Name" name="name" autoComplete="username" />
        <Field
          label="Password"
          name="password"
          type="password"
          autoComplete="current-password"
        />
      </Form>
    </>
  );
}
