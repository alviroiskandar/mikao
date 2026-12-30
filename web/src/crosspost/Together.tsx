import { Pencil, Trash2, Users } from "lucide-react";

import { accountPath, hueOf, useAccounts } from "../accounts";
import { send } from "../api";
import { ConfirmButton } from "../Form";
import { Address } from "../frame/AccountSwitcher";
import { Link, useNavigate } from "../Link";
import { useAccountPages } from "../notes/account";
import type {
  CrossPostResults,
  ScheduledPost,
  ScheduledState,
  ScheduledTogether,
} from "../pagedata.gen";
import "./crosspost.css";
import { Named } from "./Named";

export const states: Record<ScheduledState, string> = {
  pending: "waits for its time",
  sending: "is being sent at this moment",
  posted: "posted",
  failed: "was not posted",
  unknown: "may have been posted or not",
  cancelled: "canceled",
};

/** Whether it can still be changed or cancelled with others. */
export const stillWaits = ({ state }: Pick<ScheduledTogether, "state">) =>
  state === "pending" || state === "failed";

interface Props {
  post: ScheduledPost;
  /** Whether the account of the page can be used. */
  usable: boolean;
  /** Shows what could not be done, or removes it. */
  tell: (problem: string) => void;
}

/** Shows which posts of other accounts belong to a scheduled one. */
export function Together({ post, usable, tell }: Props) {
  const { all } = useAccounts();
  const pages = useAccountPages();
  const { reload } = useNavigate();
  if (post.together.length < 2) return null;
  const waiting = post.together.filter(stillWaits);

  async function cancel() {
    tell("");
    const { results } = await send<CrossPostResults>(
      "POST",
      "/me/crossposts/scheduled/cancel",
      {
        posts: waiting.map(({ connection, id, version }) => ({
          connection,
          id,
          version,
        })),
      },
    );
    tell(
      results
        .filter(({ problem }) => problem !== null)
        .map(({ account, problem }) => `${account}: ${problem?.message}`)
        .join(" "),
    );
    reload();
  }

  return (
    <div className="crosspost">
      <p className="with-sign">
        <Users />
        <span>These accounts were to post it together:</span>
      </p>
      <ul className="crosspost-targets">
        {post.together.map((one) => {
          const account = all.find(({ id }) => id === one.connection);
          const base = accountPath({ address: one.account });
          return (
            <li key={one.id} className={account && hueOf(account, all)}>
              {account ? (
                <Named account={account} />
              ) : (
                <Address address={one.account} />
              )}
              <span>
                <small>
                  {states[one.state]}
                  {one.ownText && ", with a text of its own"}
                  {one.id === post.id && ", shown here"}
                </small>{" "}
                {one.id !== post.id && (
                  <Link
                    href={
                      one.noteId
                        ? `${base}/notes/${encodeURIComponent(one.noteId)}`
                        : `${base}/scheduled`
                    }
                    aria-label={`Show that of ${one.account}`}
                  >
                    Show it
                  </Link>
                )}
              </span>
            </li>
          );
        })}
      </ul>
      {waiting.length > 1 && (
        <div className="actions">
          {usable && stillWaits(post) && (
            <Link
              className="button"
              href={`${pages.scheduled}/${post.id}?all=1`}
            >
              <Pencil />
              Change all {waiting.length}
            </Link>
          )}
          <ConfirmButton
            label={`Cancel all ${waiting.length}`}
            icon={<Trash2 />}
            destroys
            question={`Cancel the posts of ${waiting.length} accounts?`}
            action={cancel}
          >
            <ul>
              {waiting.map(({ id, account }) => (
                <li key={id}>{account}</li>
              ))}
            </ul>
            <p>
              Their texts are deleted. Files stay in the drives of the accounts.
            </p>
          </ConfirmButton>
        </div>
      )}
    </div>
  );
}
