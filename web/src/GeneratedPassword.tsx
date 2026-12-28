import type { User } from "./pagedata.gen";

/** What mikao answers once it has made up a password. */
export type UserWithPassword = User & { password: string };

/** Shows the password. Whoever uses it has it announced. */
export function GeneratedPassword({ name, password }: UserWithPassword) {
  return (
    <div className="notice">
      <p>
        The new password of <strong>{name}</strong>:
      </p>
      <p>
        <code className="secret">{password}</code>
      </p>
      <p>
        It is shown only this once. {name} can change it in the settings after
        logging in.
      </p>
    </div>
  );
}
