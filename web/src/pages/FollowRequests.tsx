import { useContext } from "react";

import { useKept } from "../kept";
import { Link } from "../Link";
import { AccountPath, acct } from "../notes/account";
import "../notes/notes.css";
import type { FollowRequests as Data } from "../pagedata.gen";
import { type Answer, AnswerButtons } from "../users/follow";
import { More, usePaged } from "../users/paged";
import { UserItem } from "../users/UserItem";

export function FollowRequests({ data: { requests, first } }: { data: Data }) {
  const base = useContext(AccountPath);
  const { list, load } = usePaged(requests, "/follow-requests");
  // Those who were answered stay, so that nothing moves under the pointer.
  const [answers, setAnswers] = useKept<Record<string, Answer>>("answers", {});
  return (
    <>
      <h1>Follow requests</h1>
      {!first && (
        <p>
          <Link href={`${base}/follow-requests`}>Go to the latest</Link>
        </p>
      )}
      {list.items.length === 0 ? (
        <p>Nobody asks to follow this account.</p>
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
                    answered={(answer) =>
                      setAnswers((last) => ({ ...last, [user.id]: answer }))
                    }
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
