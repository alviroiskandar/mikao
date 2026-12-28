import { useEffect, useState } from "react";
import { flushSync } from "react-dom";

import type { User } from "./pagedata.gen";

/** What mikao answers once it has made up a password. */
export type UserWithPassword = User & { password: string };

/**
 * Keeps such an answer until the reader leaves the page. Browsers may
 * keep a page they leave, to show it again on the way back, hence the
 * event. It must be gone before the page is frozen, so React may not
 * put that off.
 */
export function useGeneratedPassword() {
  const [answer, setAnswer] = useState<UserWithPassword>();
  useEffect(() => {
    const forget = () => flushSync(() => setAnswer(undefined));
    addEventListener("pagehide", forget);
    return () => removeEventListener("pagehide", forget);
  }, []);
  return [answer, setAnswer] as const;
}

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
