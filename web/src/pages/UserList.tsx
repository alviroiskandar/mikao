import { ArrowUp, Lock, UsersRound } from "lucide-react";
import { Link } from "../Link";
import { PageHead, Refresh } from "../live/PageHead";
import { useAccountPages } from "../notes/account";
import { PlainMfm } from "../notes/Mfm";
import type { UserList as Data, FollowList } from "../pagedata.gen";
import { More, usePaged } from "../users/paged";
import { UserItem } from "../users/UserItem";
import { UserNavigation } from "../users/UserNavigation";

export const listLabels: Record<FollowList, string> = {
  followers: "Followers",
  following: "Followed users",
};

export function UserList({ data }: { data: Data }) {
  const { profile, list: name, users, hidden, first } = data;
  const { user } = profile;
  const page = useAccountPages().user(user.username, user.host);
  const { list, load } = usePaged(
    users,
    `/users/${encodeURIComponent(user.id)}/${name}`,
  );
  return (
    <>
      <PageHead heading={<h1>{listLabels[name]}</h1>}>
        <Refresh />
      </PageHead>
      <p>
        <Link href={page}>
          <PlainMfm text={user.name || user.username} emojis={user.emojis} />
        </Link>{" "}
        <bdi className="muted">@{profile.acct}</bdi>
      </p>
      <UserNavigation profile={profile} shown={name} />
      {!first && (
        <p>
          <Link className="button" href={`${page}/${name}`} anew>
            <ArrowUp />
            Go to the latest
          </Link>
        </p>
      )}
      {hidden ? (
        <div className="nothing">
          <Lock />
          <p>This user does not let the account see this list.</p>
        </div>
      ) : list.items.length === 0 ? (
        <div className="nothing">
          <UsersRound />
          <p>There is nobody{first ? " yet" : " in this part"}.</p>
        </div>
      ) : (
        <ul className="notes">
          {list.items.map(({ user, relation }) => (
            <li key={user.id} data-anchor={user.id}>
              <UserItem user={user} relation={relation} />
            </li>
          ))}
        </ul>
      )}
      <More list={list} load={load} path={`/users/${profile.acct}/${name}`} />
    </>
  );
}
