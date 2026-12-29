import {
  AtSign,
  Bell,
  CalendarClock,
  ChartColumn,
  Download,
  FlaskConical,
  KeyRound,
  LogIn,
  type LucideIcon,
  MessagesSquare,
  Plug,
  Quote,
  Repeat2,
  Reply,
  Shield,
  SmilePlus,
  TriangleAlert,
  Trophy,
  UserRoundCheck,
  UserRoundPlus,
} from "lucide-react";
import { type ReactNode, useContext } from "react";

import { Avatar } from "../Avatar";
import { useAccounts } from "../accounts";
import { Link } from "../Link";
import { AccountPath } from "../notes/account";
import { Name } from "../notes/Note";
import { NoteItem } from "../notes/NoteItem";
import { ReactionEmoji } from "../notes/Reactions";
import type {
  Notification,
  NotificationType,
  NotificationUser,
} from "../pagedata.gen";
import { Time } from "../Time";
import "./notifications.css";

/** A notification, or several similar ones. */
export function NotificationItem({ about }: { about: Notification }) {
  const base = useContext(AccountPath);
  const { current } = useAccounts();
  const { type, by, note, text } = about;
  const Icon = icons[type];
  return (
    <article className="notification">
      <p className="notification-what">
        <span className="notification-sign">
          {/* What has no other cause is about the account itself. */}
          <Avatar url={by[0]?.user.avatarUrl ?? current?.avatarUrl ?? ""} />
          <span className="notification-type">
            <Icon />
          </span>
        </span>
        <span>
          {sentences[type](about)}{" "}
          <span className="muted">
            <Time value={about.createdAt} />
          </span>
        </span>
      </p>
      <div className="notification-about">
        {/* Strangers write it, so it is no markup. */}
        {text !== "" && (
          <blockquote className="notification-text">{text}</blockquote>
        )}
        {type === "receiveFollowRequest" && (
          <p>
            <Link className="button" href={`${base}/follow-requests`}>
              <UserRoundCheck />
              Answer follow requests
            </Link>
          </p>
        )}
        {note && <NoteItem note={note} />}
      </div>
    </article>
  );
}

const icons: Record<NotificationType, LucideIcon> = {
  note: Bell,
  follow: UserRoundPlus,
  mention: AtSign,
  reply: Reply,
  renote: Repeat2,
  quote: Quote,
  reaction: SmilePlus,
  pollEnded: ChartColumn,
  scheduledNotePosted: CalendarClock,
  scheduledNotePostFailed: TriangleAlert,
  receiveFollowRequest: UserRoundPlus,
  followRequestAccepted: UserRoundCheck,
  roleAssigned: Shield,
  chatRoomInvitationReceived: MessagesSquare,
  achievementEarned: Trophy,
  exportCompleted: Download,
  login: LogIn,
  createToken: KeyRound,
  app: Plug,
  test: FlaskConical,
  other: Bell,
};

/** What happened, in words. The type check fails if a type has none. */
const sentences: Record<NotificationType, (about: Notification) => ReactNode> =
  {
    note: ({ by }) => <>{who(by)} posted a note</>,
    follow: ({ by }) => <>{who(by)} followed you</>,
    mention: ({ by }) => <>{who(by)} mentioned you</>,
    reply: ({ by }) => <>{who(by)} replied to you</>,
    renote: ({ by }) => <>{who(by)} renoted your note</>,
    quote: ({ by }) => <>{who(by)} quoted your note</>,
    reaction: ({ by }) => <>{who(by)} reacted to your note</>,
    // It also comes for polls of others in which one has voted.
    pollEnded: () => "A poll has ended",
    scheduledNotePosted: () => "Your scheduled note was posted",
    scheduledNotePostFailed: () => "A scheduled note could not be posted",
    receiveFollowRequest: ({ by }) => <>{who(by)} asks to follow you</>,
    followRequestAccepted: ({ by }) => (
      <>{who(by)} accepted your follow request</>
    ),
    roleAssigned: ({ subject }) => <>You were given the role {name(subject)}</>,
    chatRoomInvitationReceived: ({ by, subject }) => (
      <>
        {who(by)} invited you to the chat room {name(subject)}
      </>
    ),
    achievementEarned: ({ subject }) => (
      <>You earned the achievement {name(subject)}</>
    ),
    exportCompleted: ({ subject }) => (
      <>The export of your data is finished: {name(subject)}</>
    ),
    login: () => "Somebody logged in to this account",
    createToken: () => "An access token was made for this account",
    app: ({ subject }) =>
      subject === "" ? "An app says" : <>An app says: {name(subject)}</>,
    test: () => "This is a test notification",
    other: ({ misskeyType }) => (
      <>
        Something happened that mikao does not know about: {name(misskeyType)}
      </>
    ),
  };

const name = (text: string) => <bdi lang="">{text}</bdi>;

/** A page can have as many as it has notifications. */
const maxNames = 10;

function who(by: NotificationUser[]): ReactNode {
  if (by.length === 0) return "Somebody";
  const shown = by.slice(0, maxNames);
  const more = by.length - shown.length;
  return (
    <>
      {shown.map(({ user, reaction, reactionUrl }, index) => (
        // One user can be there several times.
        // biome-ignore lint/suspicious/noArrayIndexKey: it never changes
        <span key={index}>
          {index > 0 &&
            (more === 0 && index === by.length - 1 ? " and " : ", ")}
          {reaction !== "" && (
            <>
              <ReactionEmoji reaction={reaction} url={reactionUrl} />{" "}
            </>
          )}
          <Name user={user} />
        </span>
      ))}
      {more > 0 && ` and ${more} more`}
    </>
  );
}
