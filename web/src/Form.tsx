import { KeyRound, Smartphone, X } from "lucide-react";
import {
  type ChangeEvent,
  type ReactNode,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";

import { Acting } from "./Acting";
import { useAccounts } from "./accounts";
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
  icon?: ReactNode;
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
export function Form({ label, icon, submit, children }: FormProps) {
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
      <button type="submit" className="main-button" disabled={!ready}>
        {icon}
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
  className?: string | undefined;
}

/** A button that changes something at once. */
export function ActionButton({
  action,
  children,
  title,
  className,
}: ActionButtonProps) {
  const ready = useReady();
  const { run, busy, error } = useAction(action);
  return (
    <>
      <button
        type="button"
        className={className}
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
      <Link
        className="button"
        href={href}
        follow={() => void run()}
        aria-busy={busy}
      >
        {children}
      </Link>
      {error && <Problem text={error} />}
    </>
  );
}

interface ConfirmProps {
  /** What the button says, and again the one that confirms. */
  label: string;
  /** Of both buttons. */
  icon?: ReactNode;
  /** Whether it takes something away that does not come back. */
  destroys?: boolean;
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
        className={props.destroys ? "bad-button" : undefined}
        aria-haspopup="dialog"
        aria-label={props.title}
        onClick={() => setOpen(true)}
      >
        {props.icon}
        <span className="word">{props.label}</span>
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
  icon,
  destroys = false,
  question,
  children,
  action,
  done,
  closed,
}: ConfirmProps & { closed: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  const { current } = useAccounts();
  useEffect(() => dialog.current?.showModal(), []);
  return (
    <dialog
      ref={dialog}
      role="alertdialog"
      aria-labelledby={`${id}question`}
      aria-describedby={`${id}text`}
      onClose={closed}
    >
      {current && <Acting account={current}>With your account</Acting>}
      <h2 id={`${id}question`}>{question}</h2>
      <div id={`${id}text`}>{children}</div>
      <div className="actions">
        <button type="button" onClick={() => dialog.current?.close()}>
          <X />
          Cancel
        </button>
        <ActionButton
          className={destroys ? "bad-button" : "main-button"}
          action={async () => {
            await action();
            dialog.current?.close();
            done?.();
          }}
        >
          {icon}
          {label}
        </ActionButton>
      </div>
    </dialog>
  );
}

interface FieldProps {
  label: string;
  icon?: ReactNode;
  name: string;
  type?: "text" | "password";
  autoComplete: string;
  defaultValue?: string;
  hint?: string;
  /** Which keyboard a phone shows. */
  inputMode?: "numeric";
  /** Whether it takes the focus when it appears. */
  focused?: boolean;
  onChange?: (event: ChangeEvent<HTMLInputElement>) => void;
}

const focus = (element: HTMLElement | null) => element?.focus();

export function Field({ label, icon, hint, focused, ...input }: FieldProps) {
  return (
    <label className="field">
      <span>{label}</span>
      <span className={icon ? "with-icon" : undefined}>
        {icon}
        <input
          {...input}
          ref={focused ? focus : null}
          required
          autoCapitalize="none"
          spellCheck={false}
        />
      </span>
      {hint && <small>{hint}</small>}
    </label>
  );
}

/** Tells password managers whose password a form asks for. */
export function OwnName({ name }: { name: string }) {
  return (
    <input
      type="text"
      name="username"
      autoComplete="username"
      value={name}
      readOnly
      hidden
    />
  );
}

/**
 * The code of the second login step, under the name "code". Recovery codes
 * have letters, which the keyboard for numbers lacks, so they have a field
 * of their own.
 */
export function CodeField({ focused = false }: { focused?: boolean }) {
  const ready = useReady();
  const [recovery, setRecovery] = useState(false);
  const [switched, setSwitched] = useState(false);
  return (
    <div className="code">
      {recovery ? (
        <Field
          key="recovery"
          label="Recovery code"
          name="code"
          icon={<KeyRound />}
          autoComplete="off"
          hint="One of those you got when you turned the second login step on. Each works once."
          focused
        />
      ) : (
        <Field
          key="app"
          label="Code from your authenticator app"
          name="code"
          icon={<Smartphone />}
          autoComplete="one-time-code"
          inputMode="numeric"
          focused={focused || switched}
        />
      )}
      <button
        type="button"
        disabled={!ready}
        onClick={() => {
          setRecovery(!recovery);
          setSwitched(true);
        }}
      >
        {recovery ? <Smartphone /> : <KeyRound />}
        {recovery ? "Use a code from the app" : "Use a recovery code"}
      </button>
    </div>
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
