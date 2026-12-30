import { ArrowUp, UserRoundPlus } from "lucide-react";
import { useContext } from "react";

import { useAccounts } from "../accounts";

import { useKept } from "../kept";
import { Link } from "../Link";
import { PageHead, Refresh } from "../live/PageHead";
import { AccountPath, acct } from "../notes/account";
import "../notes/notes.css";
import type { FollowRequests as Data } from "../pagedata.gen";
import { useUnread } from "../unread";
import { type Answer, AnswerButtons } from "../users/follow";
import { More, usePaged } from "../users/paged";
import { UserItem } from "../users/UserItem";

export function FollowRequests({ data: { requests, first } }: { data: Data }) {
  const base = useContext(AccountPath);
  // Those who were answered stay, so that nothing moves under the pointer.
  const [answers, setAnswers] = useKept<Record<string, Answer>>("answers", {});
  const { list, load } = usePaged(requests, "/follow-requests", {
    staysPut: Object.keys(answers).length > 0,
  });
  const { current } = useAccounts();
  const { report } = useUnread();
  function answered(id: string, answer: Answer) {
    const now = { ...answers, [id]: answer };
    setAnswers((last) => ({ ...last, [id]: answer }));
    // Without the mark in the navigation once nobody waits any more.
    if (
      current !== null &&
      first &&
      list.next === null &&
      list.items.every(({ user }) => now[user.id] !== undefined)
    ) {
      report(current.id, { followRequests: false });
    }
  }
  return (
    <>
      <PageHead heading={<h1>Follow requests</h1>}>
        <Refresh />
      </PageHead>
      {!first && (
        <p>
          <Link className="button" href={`${base}/follow-requests`} anew>
            <ArrowUp />
            Go to the latest
          </Link>
        </p>
      )}
      {list.items.length === 0 ? (
        <div className="nothing">
          <UserRoundPlus />
          <p>Nobody asks to follow this account.</p>
        </div>
      ) : (
        <ul className="notes">
          {list.items.map(({ user }) => (
            <li key={user.id} data-anchor={user.id}>
              <UserItem user={user}>
                <p role="status">
                  {answers[user.id] && says[answers[user.id] as Answer]}
                </p>
                {answers[user.id] === undefined && (
                  <AnswerButtons
                    userId={user.id}
                    acct={acct(user.username, user.host)}
                    answered={(answer) => answered(user.id, answer)}
                  />
                )}
              </UserItem>
            </li>
          ))}
        </ul>
      )}
      <More list={list} load={load} path="/follow-requests" />
    </>
  );
}

const says: Record<Answer, string> = {
  accept: "They follow this account now.",
  reject: "The request was rejected.",
};
