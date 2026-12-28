import { type ReactNode, useEffect, useRef, useState } from "react";

import { ApiError } from "./api";
import { useNavigate } from "./Link";

/** False until the script runs, on the server too. */
function useReady(): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => setReady(true), []);
  return ready;
}

/**
 * Runs one action at a time and keeps the message of its failure. If the
 * session has ended, the document is loaded, which leads to the login.
 */
function useAction(action: () => Promise<void>) {
  const { leave } = useNavigate();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const running = useRef(false);

  async function run() {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (caught) {
      if (!(caught instanceof ApiError)) throw caught;
      if (caught.code === "not_logged_in") leave(location.href);
      else setError(caught.message);
    } finally {
      running.current = false;
      setBusy(false);
    }
  }
  return { run, busy, error };
}

function Problem({ text }: { text: string }) {
  return (
    <p className="problem" role="alert">
      {text}
    </p>
  );
}

interface FormProps {
  /** What the button says. */
  label: string;
  /** Throws an ApiError to show its message. */
  submit: (values: FormData, form: HTMLFormElement) => Promise<void>;
  children: ReactNode;
}

/**
 * A form that the script sends. The browser must never do that by
 * itself, which would put passwords into the URL: hence the method, and
 * a button that waits for the script. The fields are left to the
 * browser, so that nothing is lost that was typed before.
 */
export function Form({ label, submit, children }: FormProps) {
  const ready = useReady();
  const form = useRef<HTMLFormElement>(null);
  const { run, busy, error } = useAction(async () => {
    if (form.current) await submit(new FormData(form.current), form.current);
  });
  return (
    <form
      ref={form}
      method="post"
      aria-busy={busy}
      onSubmit={(event) => {
        event.preventDefault();
        void run();
      }}
    >
      {children}
      {error && <Problem text={error} />}
      <button type="submit" disabled={!ready}>
        {label}
      </button>
    </form>
  );
}

interface ActionButtonProps {
  action: () => Promise<void>;
  children: ReactNode;
  /** Says more than the text, where several buttons have the same. */
  title?: string;
}

/** A button that changes something at once. */
export function ActionButton({ action, children, title }: ActionButtonProps) {
  const ready = useReady();
  const { run, busy, error } = useAction(action);
  return (
    <>
      <button
        type="button"
        disabled={!ready}
        aria-busy={busy}
        aria-label={title}
        onClick={() => void run()}
      >
        {children}
      </button>
      {error && <Problem text={error} />}
    </>
  );
}

interface FieldProps {
  label: string;
  name: string;
  type?: "text" | "password";
  autoComplete: string;
  hint?: string;
}

export function Field({ label, hint, ...input }: FieldProps) {
  return (
    <label className="field">
      <span>{label}</span>
      <input {...input} required autoCapitalize="none" spellCheck={false} />
      {hint && <small>{hint}</small>}
    </label>
  );
}
