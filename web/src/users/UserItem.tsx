import type { ReactNode } from "react";

import { acct } from "../notes/account";
import { Name } from "../notes/Note";
import { webUrl } from "../notes/url";
import type { MisskeyUser, Relation } from "../pagedata.gen";
import "./users.css";

interface Props {
  user: MisskeyUser;
  relation?: Relation | null;
  children?: ReactNode;
}

/** A user in a list. */
export function UserItem({ user, relation = null, children }: Props) {
  return (
    <div className="user-item">
      <UserAvatar url={user.avatarUrl} className="avatar" />
      <div>
        <Name user={user} />{" "}
        <bdi className="muted">@{acct(user.username, user.host)}</bdi>
        {user.isBot && <span className="marker">Bot</span>}
        {relation !== null &&
          marks
            .filter(([of]) => relation[of])
            .map(([of, text]) => (
              <span key={of} className="marker">
                {text}
              </span>
            ))}
        {children}
      </div>
    </div>
  );
}

const marks: [keyof Relation, string][] = [
  ["following", "Followed by this account"],
  ["requested", "Asked to be followed"],
  ["followed", "Follows this account"],
  ["requests", "Asks to follow this account"],
  ["blocking", "Blocked by this account"],
  ["blocked", "Blocks this account"],
  ["muted", "Muted by this account"],
];

/** The picture of a user, which any server can have, or a blank disc. */
export function UserAvatar({
  url,
  className,
}: {
  url: string;
  className: string;
}) {
  const image = webUrl(url);
  if (image === null) return <span className={className} />;
  return (
    <img
      className={className}
      src={image.href}
      alt=""
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
    />
  );
}
