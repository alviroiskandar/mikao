import { useState } from "react";

import { hueOf, useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { Address } from "../frame/AccountSwitcher";
import { type Draft, postOf } from "../notes/draft";
import type {
  Account,
  CrossPostResults,
  ScheduledPost,
  ScheduledTogether,
} from "../pagedata.gen";
import "./crosspost.css";
import { Named } from "./Named";
import { commonOf } from "./state";
import { states, stillWaits } from "./Together";

export type EditingAll = ReturnType<typeof useEditAll>;

/**
 * Has a composer change all posts that were scheduled together, and not only
 * that of the account of the page. Files stay as they are.
 */
export function useEditAll(
  account: Account,
  edited: ScheduledPost | undefined,
  all: boolean,
) {
  const together = edited?.together ?? [];
  const others = together.filter((one) => one.id !== edited?.id);
  const waiting = others.filter(stillWaits);
  /** Null for the text of the composer. */
  const [texts, setTexts] = useState<Record<string, string | null>>(() =>
    Object.fromEntries(
      waiting.map(({ id, text }) => [
        id,
        text === edited?.post?.text ? null : text,
      ]),
    ),
  );

  async function submit(sending: Draft, at: Date) {
    if (!edited) return;
    const named = (post: ScheduledTogether) => ({
      connection: post.connection,
      id: post.id,
      version: post.version,
      text: texts[post.id] ?? null,
    });
    const { results } = await send<CrossPostResults>(
      "PUT",
      "/me/crossposts/scheduled",
      {
        at: at.toISOString(),
        post: commonOf(postOf(sending, null, account.can)),
        posts: together
          .filter((one) => one.id === edited.id || stillWaits(one))
          .map(named),
      },
    );
    const problems = results.filter(({ problem }) => problem !== null);
    if (problems.length > 0) {
      throw new ApiError(
        problems[0]?.problem?.code ?? "",
        `Nothing was changed. ${problems
          .map(({ account, problem }) => `${account}: ${problem?.message}`)
          .join(" ")} Load the page again to change the others.`,
      );
    }
  }
  return {
    active: all && waiting.length > 0,
    others,
    texts,
    write: (id: string, text: string | null) =>
      setTexts((last) => ({ ...last, [id]: text })),
    submit,
  };
}

/** Shows the other posts that are changed too, with their texts. */
export function EditAll({
  editing,
  draft,
}: {
  editing: EditingAll;
  draft: Draft;
}) {
  const { all } = useAccounts();
  const { others, texts, write } = editing;
  return (
    <section className="crosspost" aria-label="Other accounts">
      <strong>This also changes the posts of these accounts</strong>
      <ul className="crosspost-targets">
        {others.map((one) => {
          const account = all.find(({ id }) => id === one.connection);
          const text = texts[one.id] ?? null;
          return (
            <li key={one.id} className={account && hueOf(account, all)}>
              {account ? (
                <Named account={account} />
              ) : (
                <Address address={one.account} />
              )}
              {!stillWaits(one) ? (
                <small>It {states[one.state]}, and stays as it is.</small>
              ) : text === null ? (
                <div className="actions">
                  <button
                    type="button"
                    aria-label={`Another text for ${one.account}`}
                    onClick={() => write(one.id, draft.text)}
                  >
                    Another text
                  </button>
                </div>
              ) : (
                <div className="crosspost-text">
                  <label className="field">
                    <span>Text for this account</span>
                    <textarea
                      value={text}
                      onChange={(event) => write(one.id, event.target.value)}
                    />
                  </label>
                  <div className="actions">
                    <button type="button" onClick={() => write(one.id, null)}>
                      Use the text above
                    </button>
                    <small>{Array.from(text).length} characters</small>
                  </div>
                </div>
              )}
            </li>
          );
        })}
      </ul>
      <p>
        <small>
          Files stay as they are. To change them, change each post for itself.
        </small>
      </p>
    </section>
  );
}
