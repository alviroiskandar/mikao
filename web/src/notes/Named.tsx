import { UserRoundPlus } from "lucide-react";

import { sendAs } from "../api";
import { ActionButton } from "../Form";
import type { Account, MisskeyUser, Target } from "../pagedata.gen";
import { wordsOf } from "../words";
import { acct } from "./account";
import type { Draft, Recipient } from "./draft";
import { isNamed, namesFor, othersIn } from "./names";
import { isOwn } from "./writes";

interface Props {
  account: Account;
  target: Target | null;
  draft: Draft;
  add: (users: Recipient[]) => void;
}

/**
 * Says where the names in a text differ from what its author may think: who
 * gets a direct note, and who is told of a reply.
 */
export function Named({ account, target, draft, add }: Props) {
  const { visibility, text, names } = draft;
  if (visibility === "specified") {
    const others = othersIn(draft, account);
    if (others.length === 0) return null;
    return <NotChosen account={account} names={others} add={add} />;
  }
  if (target === null || target.quote || names === undefined) return null;
  const { author } = target.note;
  const { note } = wordsOf(account);
  const { omitted } = namesFor(target, account);
  const isUntold =
    account.can.namesRecipients &&
    !isOwn(target.note, account) &&
    !isNamed(author, text, account);
  return (
    <>
      {isUntold && (
        <p className="muted">
          @{acct(author.username, author.host)} will not be told of this reply,
          as its text does not name them.
        </p>
      )}
      {omitted > 0 && (
        <p className="muted">
          {omitted} more whom the other {note} names are left out.
        </p>
      )}
    </>
  );
}

interface NotChosenProps extends Pick<Props, "account" | "add"> {
  names: { username: string; host: string }[];
}

/** A name alone does not say whether somebody gets a direct note. */
function NotChosen({ account, names, add }: NotChosenProps) {
  const one = names.length === 1;
  const { note } = wordsOf(account);
  async function addThem() {
    const found: Recipient[] = [];
    for (const { username, host } of names) {
      const name = encodeURIComponent(`@${acct(username, host)}`);
      const user = await sendAs<MisskeyUser>(
        account,
        "GET",
        `/recipients?name=${name}`,
      );
      if (!found.some(({ id }) => id === user.id)) {
        found.push({ id: user.id, username: user.username, host: user.host });
      }
    }
    add(found);
  }
  return (
    <div className="notice">
      <p>
        The {note} also names{" "}
        <strong>
          {names
            .map(({ username, host }) => `@${acct(username, host)}`)
            .join(", ")}
        </strong>
        , {one ? "who is" : "who are"} not among those who get it.{" "}
        {account.can.namesRecipients
          ? `If ${one ? "this user exists" : "they exist"}, it cannot be posted like this.`
          : "A user of another server may get it all the same."}
      </p>
      <ActionButton action={addThem}>
        <UserRoundPlus />
        {one ? "Send it to this user, too" : "Send it to these users, too"}
      </ActionButton>
    </div>
  );
}
