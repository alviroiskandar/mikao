import { acct } from "../notes/account";
import type { MisskeyUser } from "../pagedata.gen";

/** The name of a user with the host, which can begin a line of its own. */
export function Acct({
  user: { username, host },
}: {
  user: Pick<MisskeyUser, "username" | "host">;
}) {
  const [name, ...rest] = `@${acct(username, host)}`.split(/(?=@[^@]*$)/);
  return (
    <bdi className="muted acct">
      {name}
      {rest.length > 0 && <wbr />}
      {rest}
    </bdi>
  );
}
