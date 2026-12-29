import {
  Ban,
  BellOff,
  Bot,
  Clock,
  Heart,
  type LucideIcon,
  UserRoundCheck,
  UserRoundPlus,
} from "lucide-react";
import type { ReactNode } from "react";

import { AvatarLink, Name } from "../notes/Note";
import { webUrl } from "../notes/url";
import type { MisskeyUser, Relation } from "../pagedata.gen";
import { Acct } from "./Acct";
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
      <AvatarLink user={user}>
        <UserAvatar url={user.avatarUrl} className="avatar" />
      </AvatarLink>
      <div>
        <Name user={user} /> <Acct user={user} />
        {user.isBot && (
          <span className="marker">
            <Bot />
            Bot
          </span>
        )}
        {relation !== null &&
          marks
            .filter(([of]) => relation[of])
            .map(([of, text, Icon]) => (
              <span key={of} className="marker">
                <Icon />
                {text}
              </span>
            ))}
        {children}
      </div>
    </div>
  );
}

const marks: [keyof Relation, string, LucideIcon][] = [
  ["following", "Followed by this account", UserRoundCheck],
  ["requested", "Asked to be followed", Clock],
  ["followed", "Follows this account", Heart],
  ["requests", "Asks to follow this account", UserRoundPlus],
  ["blocking", "Blocked by this account", Ban],
  ["blocked", "Blocks this account", Ban],
  ["muted", "Muted by this account", BellOff],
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
