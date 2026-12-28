import { Link } from "../Link";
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
      <h1>{listLabels[name]}</h1>
      <p>
        <Link href={page}>
          <PlainMfm text={user.name || user.username} emojis={user.emojis} />
        </Link>{" "}
        <bdi className="muted">@{profile.acct}</bdi>
      </p>
      <UserNavigation profile={profile} shown={name} />
      {!first && (
        <p>
          <Link href={`${page}/${name}`}>Go to the latest</Link>
        </p>
      )}
      {hidden ? (
        <p>This user does not let the account see this list.</p>
      ) : list.items.length === 0 ? (
        <p>There is nobody{first ? " yet" : " in this part"}.</p>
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
