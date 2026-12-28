import { type ReactNode, useEffect, useId, useRef, useState } from "react";

import { ApiError } from "./api";
import { Link, useNavigate } from "./Link";
import type { Role } from "./pagedata.gen";

/** False until the script runs, on the server too. */
export function useReady(): boolean {
  const [ready, setReady] = useState(false);
  useEffect(() => setReady(true), []);
  return ready;
}

/**
 * Runs one action at a time and keeps the message of its failure. If the
 * session has ended, the document is loaded, which leads to the login.
 */
export function useAction(action: () => Promise<void>) {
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

export function Problem({ text }: { text: string }) {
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

interface LoadLinkProps {
  /** The page that has the same, for when the script does not run. */
  href: string;
  /** Adds to the page that is shown. */
  load: () => Promise<void>;
  children: ReactNode;
}

/** A link to more of what the page has, which the script adds to it. */
export function LoadLink({ href, load, children }: LoadLinkProps) {
  const { run, busy, error } = useAction(load);
  return (
    <>
      <Link href={href} follow={() => void run()} aria-busy={busy}>
        {children}
      </Link>
      {error && <Problem text={error} />}
    </>
  );
}

interface ConfirmProps {
  /** What the button says, and again the one that confirms. */
  label: string;
  /** Says more than the label, where several buttons have the same. */
  title?: string;
  question: string;
  /** What will happen. */
  children: ReactNode;
  action: () => Promise<void>;
  /** Runs after the action, once the question is gone. */
  done?: () => void;
}

/** A button that asks before it does something. */
export function ConfirmButton(props: ConfirmProps) {
  const ready = useReady();
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        disabled={!ready}
        aria-haspopup="dialog"
        aria-label={props.title}
        onClick={() => setOpen(true)}
      >
        {props.label}
      </button>
      {open && <Confirmation {...props} closed={() => setOpen(false)} />}
    </>
  );
}

/**
 * The browser keeps the focus within a modal dialog, closes it with the
 * escape key and then returns the focus. It begins at the first button,
 * which is therefore the harmless one.
 */
export function Confirmation({
  label,
  question,
  children,
  action,
  done,
  closed,
}: ConfirmProps & { closed: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => dialog.current?.showModal(), []);
  return (
    <dialog
      ref={dialog}
      role="alertdialog"
      aria-labelledby={`${id}question`}
      aria-describedby={`${id}text`}
      onClose={closed}
    >
      <h2 id={`${id}question`}>{question}</h2>
      <div id={`${id}text`}>{children}</div>
      <div className="actions">
        <button type="button" onClick={() => dialog.current?.close()}>
          Cancel
        </button>
        <ActionButton
          action={async () => {
            await action();
            dialog.current?.close();
            done?.();
          }}
        >
          {label}
        </ActionButton>
      </div>
    </dialog>
  );
}

interface FieldProps {
  label: string;
  name: string;
  type?: "text" | "password";
  autoComplete: string;
  defaultValue?: string;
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

interface RoleFieldProps {
  label: string;
  /** Those to choose from; the first is chosen at the beginning. */
  roles: Role[];
  value?: Role | undefined;
  onChange?: (role: Role) => void;
}

/** Without a value the form keeps the choice, under the name "role". */
export function RoleField({ label, roles, value, onChange }: RoleFieldProps) {
  return (
    <label className="field">
      <span>{label}</span>
      <select
        name="role"
        autoComplete="off"
        {...(value !== undefined && { value })}
        onChange={(event) => onChange?.(event.target.value as Role)}
      >
        {roles.map((role) => (
          <option key={role}>{role}</option>
        ))}
      </select>
    </label>
  );
}
