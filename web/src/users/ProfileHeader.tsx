import {
  Ban,
  Bot,
  Cake,
  CalendarDays,
  ExternalLink,
  Lock,
  MapPin,
  Pencil,
  Truck,
  UserRoundPlus,
  UsersRound,
} from "lucide-react";
import { useContext, useEffect, useId, useRef, useState } from "react";

import { accountPath, hueOf, useAccounts } from "../accounts";
import { Name } from "../frame/AccountSwitcher";
import { Popover } from "../frame/Popover";
import { useKept } from "../kept";
import { Link } from "../Link";
import { AccountPath, acct, useAccountPages } from "../notes/account";
import { Text } from "../notes/Content";
import { External } from "../notes/External";
import { PlainMfm } from "../notes/Mfm";
import { count } from "../notes/Poll";
import { webUrl } from "../notes/url";
import type { Profile } from "../pagedata.gen";
import { Time } from "../Time";
import { Acct } from "./Acct";
import { type Answer, AnswerButtons, FollowButton } from "./follow";
import { UserAvatar } from "./UserItem";
import "../notes/notes.css";
import "./users.css";

/** Characters of a description, and of a field, that show at first. */
const descriptionLength = 1500;
const fieldLength = 300;
/** As many as Misskey lets its own users have. Others show on request. */
const maxFields = 16;

/**
 * Returns the profile of the page as it is now, and a function that tells
 * of a change.
 */
export function useProfile(loaded: Profile) {
  // It begins again if the page was loaded again.
  const [kept, setKept] = useKept("profile", { loaded, now: loaded });
  const profile = kept.loaded === loaded ? kept.now : loaded;
  // The page may be told anew what it had before, while something is changed.
  const latest = useRef(loaded);
  useEffect(() => {
    latest.current = loaded;
  });
  const changed = (now: Profile) => setKept({ loaded: latest.current, now });
  return [profile, changed] as const;
}

interface Props {
  profile: Profile;
  changed: (profile: Profile) => void;
}

/** Everything about a user but their notes. */
export function ProfileHeader({ profile, changed }: Props) {
  const { user, relation, description } = profile;
  const markup = { emojis: user.emojis, host: user.host, open: false };
  const { current } = useAccounts();
  const banner = webUrl(profile.bannerUrl);
  const page = webUrl(profile.url);

  function answered(answer: Answer) {
    if (relation === null) return;
    const followed = relation.followed || answer === "accept";
    changed({
      ...profile,
      relation: { ...relation, requests: false, followed },
    });
  }

  return (
    <section className="profile" aria-label="Profile">
      {banner && (
        <img
          className="banner"
          src={banner.href}
          alt=""
          decoding="async"
          referrerPolicy="no-referrer"
        />
      )}
      <div className="profile-title">
        <UserAvatar url={user.avatarUrl} className="profile-avatar" />
        <div>
          <h1>
            <PlainMfm text={user.name || user.username} emojis={user.emojis} />
          </h1>
          <Acct user={user} />
          {user.isBot && (
            <span className="marker">
              <Bot />
              Bot
            </span>
          )}
          {profile.locked && (
            <span className="marker">
              <Lock />
              Approves followers
            </span>
          )}
          {profile.address && (
            <p className="muted">
              On other servers: <bdi>@{profile.address}</bdi>
            </p>
          )}
        </div>
      </div>
      {profile.suspended && (
        <p className="notice with-sign">
          <Ban />
          <span>The server has suspended this user.</span>
        </p>
      )}
      {profile.moved && <Moved profile={profile} />}
      {relation && <Standing profile={profile} />}
      {relation?.requests && current?.can.follow !== false && (
        <AnswerButtons
          userId={user.id}
          acct={profile.acct}
          answered={answered}
        />
      )}
      <div className="actions">
        <FollowButton profile={profile} changed={changed} />
        {profile.self && <Own profile={profile} />}
        {page && (
          <External className="button" url={page}>
            <ExternalLink />
            Open on {page.host}
          </External>
        )}
      </div>
      {description !== "" && (
        <Text
          text={description}
          content={profile.content}
          length={descriptionLength}
          {...markup}
        />
      )}
      <Fields profile={profile} />
      <dl className="profile-facts">
        {profile.createdAt !== null && (
          <>
            <dt>
              <CalendarDays />
              {user.host === "" ? "Registered" : "Known here since"}
            </dt>
            <dd>
              <Time value={profile.createdAt} exact />
            </dd>
          </>
        )}
        {profile.birthday !== "" && (
          <>
            <dt>
              <Cake />
              Birthday
            </dt>
            <dd>
              <bdi>{profile.birthday}</bdi>
            </dd>
          </>
        )}
        {profile.location !== "" && (
          <>
            <dt>
              <MapPin />
              Location
            </dt>
            <dd>
              <bdi lang="">{profile.location}</bdi>
            </dd>
          </>
        )}
      </dl>
    </section>
  );
}

function Moved({ profile: { movedTo } }: { profile: Profile }) {
  const pages = useAccountPages();
  return (
    <p className="notice with-sign">
      <Truck />
      <span>
        This user has moved to{" "}
        {movedTo === null ? (
          "another account."
        ) : (
          <Link href={pages.user(movedTo.username, movedTo.host)}>
            @{acct(movedTo.username, movedTo.host)}
          </Link>
        )}
      </span>
    </p>
  );
}

/** Says how the account and the user stand. */
function Standing({ profile: { relation, user } }: { profile: Profile }) {
  if (relation === null) return null;
  const sentences = [
    relation.following && "This account follows them.",
    relation.requested &&
      (user.host === ""
        ? "This account has asked to follow them. They have not answered yet."
        : "This account has asked to follow them. Their server has not confirmed it yet."),
    relation.followed && "They follow this account.",
    relation.requests && "They ask to follow this account.",
    relation.blocking && "This account blocks them.",
    relation.blocked && "They block this account.",
    relation.muted && "This account mutes them.",
    relation.serverBlocked && `This account blocks all of ${user.host}.`,
  ].filter(Boolean);
  if (sentences.length === 0) return null;
  return (
    <p role="status" className="with-sign">
      <UsersRound />
      <span>{sentences.join(" ")}</span>
    </p>
  );
}

function Own({ profile }: { profile: Profile }) {
  const base = useContext(AccountPath);
  const { current } = useAccounts();
  const settings = webUrl(profile.settingsUrl);
  return (
    <>
      {settings && (
        <External className="button" url={settings}>
          <Pencil />
          Edit it on {settings.host}
        </External>
      )}
      {profile.followRequests && current?.can.follow && (
        <Link className="button" href={`${base}/follow-requests`}>
          <UserRoundPlus />
          Somebody asks to follow this account
        </Link>
      )}
      <FollowFromAnother />
    </>
  );
}

/**
 * Leads to the profile as another account of the reader sees it, which is where
 * that one can follow. Which of them do already, only their servers know.
 */
function FollowFromAnother() {
  const { current, all } = useAccounts();
  const id = useId();
  const others = all.filter(
    (other) =>
      other.id !== current?.id && other.state === "active" && other.can.follow,
  );
  if (current === null || others.length === 0) return null;
  const [name, host] = current.address.split("@");
  return (
    <>
      <button type="button" popoverTarget={id}>
        <UsersRound />
        Follow from another account
      </button>
      <Popover
        id={id}
        className="sheet middle"
        aria-label="Follow from another account"
      >
        <strong className="sheet-title">
          Open {current.address} with another account, to follow it from there
        </strong>
        <ul className="account-list">
          {others.map((other) => (
            <li key={other.id} className={hueOf(other, all)}>
              <Link
                href={`${accountPath(other)}/users/${
                  other.address.endsWith(`@${host}`) ? name : current.address
                }`}
              >
                <Name account={other} />
              </Link>
            </li>
          ))}
        </ul>
      </Popover>
    </>
  );
}

function Fields({ profile: { fields, user } }: { profile: Profile }) {
  const [all, setAll] = useState(false);
  if (fields.length === 0) return null;
  const shown = all ? fields : fields.slice(0, maxFields);
  const markup = { emojis: user.emojis, host: user.host, open: false };
  return (
    <>
      <dl className="profile-fields">
        {shown.map(({ name, value, content, verifiedAt }, index) => (
          // biome-ignore lint/suspicious/noArrayIndexKey: they never move
          <div key={index}>
            <dt>
              <PlainMfm text={name} emojis={user.emojis} />
            </dt>
            <dd>
              <Text
                text={value}
                content={content}
                length={fieldLength}
                {...markup}
              />
              {verifiedAt && (
                <span className="muted">
                  The page names this user, too, says the server (
                  <Time value={verifiedAt} exact />)
                </span>
              )}
            </dd>
          </div>
        ))}
      </dl>
      {shown.length < fields.length && (
        <button type="button" onClick={() => setAll(true)}>
          Show {count(fields.length - shown.length, "more field")}
        </button>
      )}
    </>
  );
}
