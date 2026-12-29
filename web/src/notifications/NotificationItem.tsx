import {
  AtSign,
  Bell,
  CalendarClock,
  ChartColumn,
  Download,
  ExternalLink,
  Flag,
  FlaskConical,
  KeyRound,
  Library,
  LogIn,
  type LucideIcon,
  MessagesSquare,
  PartyPopper,
  Pencil,
  Plug,
  Quote,
  Repeat2,
  Reply,
  Shield,
  ShieldAlert,
  SmilePlus,
  TriangleAlert,
  Trophy,
  Unlink,
  UserRoundCheck,
  UserRoundPlus,
} from "lucide-react";
import { type ReactNode, useContext } from "react";

import { Avatar } from "../Avatar";
import { useAccounts } from "../accounts";
import { Link } from "../Link";
import { AccountPath } from "../notes/account";
import { External } from "../notes/External";
import { AvatarLink, Name } from "../notes/Note";
import { NoteItem } from "../notes/NoteItem";
import { ReactionEmoji } from "../notes/Reactions";
import { webUrl } from "../notes/url";
import type {
  Notification,
  NotificationType,
  NotificationUser,
} from "../pagedata.gen";
import { Time } from "../Time";
import { useWords, type Vocabulary } from "../words";
import "./notifications.css";

/** A notification, or several similar ones. */
export function NotificationItem({ about }: { about: Notification }) {
  const base = useContext(AccountPath);
  const { current } = useAccounts();
  const words = useWords();
  const { type, by, note, text } = about;
  const page = webUrl(about.url ?? "");
  const Icon = icons[type];
  return (
    <article className="notification">
      <p className="notification-what">
        <span className="notification-sign">
          {/* What has no other cause is about the account itself. */}
          {by[0] ? (
            <AvatarLink user={by[0].user}>
              <Avatar url={by[0].user.avatarUrl} />
            </AvatarLink>
          ) : (
            <Avatar url={current?.avatarUrl ?? ""} />
          )}
          <span className="notification-type">
            <Icon />
          </span>
        </span>
        <span>
          {sentences[type]({ ...about, words })}{" "}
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
        {page && (
          <p>
            <External className="button" url={page}>
              <ExternalLink />
              Open on {page.host}
            </External>
          </p>
        )}
        {note && <NoteItem note={note} />}
      </div>
    </article>
  );
}

/** A notification with the words of its server. */
type WordedNotice = Notification & { words: Vocabulary };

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
  edited: Pencil,
  quotedEdited: Pencil,
  followsLost: Unlink,
  moderationWarning: ShieldAlert,
  yearInReview: PartyPopper,
  userSignedUp: UserRoundPlus,
  userReported: Flag,
  collected: Library,
  collectionEdited: Library,
  other: Bell,
};

/** What happened, in words. The type check fails if a type has none. */
const sentences: Record<NotificationType, (about: WordedNotice) => ReactNode> =
  {
    note: ({ by, words }) => (
      <>
        {who(by)} {words.posted}
      </>
    ),
    follow: ({ by }) => <>{who(by)} followed you</>,
    mention: ({ by }) => <>{who(by)} mentioned you</>,
    reply: ({ by }) => <>{who(by)} replied to you</>,
    renote: ({ by, words }) => (
      <>
        {who(by)} {words.renoted} your {words.note}
      </>
    ),
    quote: ({ by, words }) => (
      <>
        {who(by)} quoted your {words.note}
      </>
    ),
    reaction: ({ by, words }) => (
      <>
        {who(by, words.reactionsDiffer)} {words.reactedTo} your {words.note}
      </>
    ),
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
    edited: ({ by, words }) => (
      <>
        {who(by)} edited a {words.note}
      </>
    ),
    quotedEdited: ({ by, words }) => (
      <>
        {who(by)} edited a {words.note} that you have quoted
      </>
    ),
    followsLost: ({ subject }) => (
      <>
        Follows between you and {name(subject)} have ended, as one side was
        blocked or suspended
      </>
    ),
    moderationWarning: ({ subject }) => (
      <>
        The moderators of the server have given you a warning.{" "}
        {Object.hasOwn(warnings, subject) && warnings[subject]}
      </>
    ),
    yearInReview: () => "Your server has put together your year in review",
    userSignedUp: ({ by }) => <>{who(by)} signed up on the server</>,
    userReported: ({ by, subject }) => (
      <>
        {who(by)} reported {subject === "" ? "somebody" : name(subject)}
      </>
    ),
    collected: ({ by, subject }) => (
      <>
        {who(by)} added you to the collection {name(subject)}
      </>
    ),
    collectionEdited: ({ by, subject }) => (
      <>
        {who(by)} edited the collection {name(subject)}, which you are in
      </>
    ),
    other: ({ misskeyType }) => (
      <>
        Something happened that mikao does not know about: {name(misskeyType)}
      </>
    ),
  };

/** What moderators of a Mastodon server have done, as it calls that. */
const warnings: Record<string, string> = {
  delete_statuses: "Some of your posts have been removed.",
  disable: "Your account has been disabled.",
  mark_statuses_as_sensitive:
    "Some of your posts have been marked as sensitive.",
  sensitive: "Your files are marked as sensitive from now on.",
  silence: "Your account has been limited.",
  suspend: "Your account has been suspended.",
};

const name = (text: string) => <bdi lang="">{text}</bdi>;

/** A page can have as many as it has notifications. */
const maxNames = 10;

function who(by: NotificationUser[], withReactions = true): ReactNode {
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
          {withReactions && reaction !== "" && (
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
