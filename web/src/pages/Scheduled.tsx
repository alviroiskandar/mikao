import {
  CalendarClock,
  ChartColumn,
  Check,
  CircleAlert,
  CircleCheck,
  Clock,
  EyeOff,
  MapPinHouse,
  Paperclip,
  Pencil,
  Plug,
  Quote,
  Reply,
  Send,
  SquarePen,
  Trash2,
  TriangleAlert,
} from "lucide-react";
import { type ReactNode, useEffect, useId, useState } from "react";

import { accountStorage, explain, problemOf, useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import { Together } from "../crosspost/Together";
import { ActionButton, ConfirmButton, Problem } from "../Form";
import { Link, useNavigate } from "../Link";
import { Refresh } from "../live/PageHead";
import { useAccountPages } from "../notes/account";
import { audienceIcons } from "../notes/audience";
import type {
  Account,
  Scheduled as Data,
  ScheduledPost,
  Visibility,
} from "../pagedata.gen";
import "../scheduled/scheduled.css";
import { offsetOf, zoneName } from "../scheduled/time";
import { Time } from "../Time";
import { useNow } from "../useNow";
import { useWords, type Vocabulary } from "../words";

/** The page of an account's scheduled posts. */
export function Scheduled({ data: { posts } }: { data: Data }) {
  const { current: account } = useAccounts();
  const pages = useAccountPages();
  const id = useId();
  const [problem, setProblem] = useState("");
  const now = useNow();
  const { note } = useWords();
  useCurrent(posts.waiting);
  if (account === null) return <h1>Scheduled posts</h1>;
  const usable = account.state === "active";
  const needsDecision = ({ state }: ScheduledPost) =>
    state === "failed" || state === "unknown";
  const list = (items: ScheduledPost[]) => (
    <ul className="scheduled">
      {items.map((post) => (
        <Item
          key={post.id}
          post={post}
          account={account}
          usable={usable}
          tell={setProblem}
        />
      ))}
    </ul>
  );
  const open = posts.waiting.filter(needsDecision);
  const waiting = posts.waiting.filter((post) => !needsDecision(post));
  return (
    <>
      <div className="page-head">
        <h1>Scheduled posts</h1>
        <Refresh />
        {usable && (
          <Link className="button main-button" href={pages.write}>
            <SquarePen />
            Write a {note}
          </Link>
        )}
      </div>
      {problem && <Problem text={problem} />}
      {!usable && (
        <div className="notice">
          <p>
            This account cannot be used ({problemOf(account.state)}), so nothing
            is posted. {account.state === "invalid" && explain("invalid", null)}{" "}
            Posts that are more than an hour late then are not sent by
            themselves any more.
          </p>
          <p>
            <Link className="button" href="/settings/connections">
              <Plug />
              Go to your connections
            </Link>
          </p>
        </div>
      )}
      {open.length > 0 && (
        <section aria-labelledby={`${id}open`}>
          <h2 id={`${id}open`}>
            <TriangleAlert />
            Not posted as planned
          </h2>
          {list(open)}
        </section>
      )}
      <section aria-labelledby={`${id}waiting`}>
        <h2 id={`${id}waiting`}>
          <CalendarClock />
          Waiting for their time
        </h2>
        {waiting.length === 0 && <p>None.</p>}
        {list(waiting)}
      </section>
      {posts.posted.length > 0 && (
        <section aria-labelledby={`${id}posted`}>
          <h2 id={`${id}posted`}>
            <CircleCheck />
            Posted in the last days
          </h2>
          {list(posts.posted)}
        </section>
      )}
      {now !== null && (
        <p>
          <small>
            Times are in your time zone, {zoneName()}, {offsetOf(new Date(now))}{" "}
            now.
          </small>
        </p>
      )}
    </>
  );
}

/** mikao looks for posts that are due every few seconds. */
const patience = 7_000;
/** How long to wait before looking again at one that is late. */
const pause = 15_000;
const longest = 24 * 60 * 60_000;

/** Loads the page again when something should have been posted. */
function useCurrent(waiting: ScheduledPost[]) {
  const { reload } = useNavigate();
  // biome-ignore lint/correctness/useExhaustiveDependencies: reload changes with each rendering
  useEffect(() => {
    const next = waiting
      .filter(({ state }) => state === "pending" || state === "sending")
      .map(({ at, retryAt }) => Date.parse(retryAt ?? at));
    if (next.length === 0) return;
    const left = Math.min(...next) + patience - Date.now();
    if (left > longest) return;
    const due = Date.now() + left;
    const look = () => {
      if (!document.hidden) reload();
    };
    // Each look cancels the one before, so the time until the first says
    // nothing about the time between them: it can be a millisecond.
    let timer = setTimeout(
      function again() {
        look();
        timer = setTimeout(again, pause);
      },
      left > 0 ? left : pause,
    );
    // Nothing was loaded while nobody was looking.
    const back = () => {
      if (Date.now() >= due) look();
    };
    document.addEventListener("visibilitychange", back);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", back);
    };
  }, [waiting]);
}

interface ItemProps {
  post: ScheduledPost;
  account: Account;
  usable: boolean;
  /** Shows what went wrong, or removes it. */
  tell: (problem: string) => void;
}

function Item({ post, account, usable, tell }: ItemProps) {
  const pages = useAccountPages();
  const { reload } = useNavigate();
  const { id, state, at, version, problem, retryAt } = post;
  const path = `/scheduled/${id}`;
  const when = new Date(at).getTime();
  const { note } = useWords();
  const now = useNow();

  async function act(method: "POST" | "DELETE", to: string, body?: object) {
    tell("");
    try {
      await sendAs(account, method, path + to, body);
    } catch (error) {
      // The scheduler or another tab was faster. The page shows with what.
      if (
        error instanceof ApiError &&
        (error.code.startsWith("scheduled_") || error.code === "not_found")
      ) {
        tell(error.message);
      } else throw error;
    }
    reload();
  }
  const cancel = async () => {
    await act("DELETE", `?version=${version}`);
    accountStorage(account).remove(`draft:scheduled:${id}`);
  };

  return (
    <li>
      <p className="scheduled-when">
        <Clock />
        <strong>
          <Time value={at} exact />
        </strong>
        {state === "sending" && ", being sent at this moment"}
        {state === "posted" && post.noteId && (
          <>
            {" "}
            <Link href={pages.note(post.noteId)}>Show the {note}</Link>
          </>
        )}
      </p>
      {problem && (
        <p className={`with-sign ${retryAt ? "" : "problem"}`}>
          <CircleAlert />
          <span>
            {problem.message}
            {retryAt && (
              <>
                {" "}
                The next try: <Time value={retryAt} />.
              </>
            )}
          </span>
        </p>
      )}
      {post.post && <Content post={post} />}
      {state === "unknown" && (
        <p className="notice warning with-sign">
          <TriangleAlert />
          <span>
            <strong>It may have been posted or not.</strong> mikao does not send
            it again by itself. Please look first:{" "}
            <Look href={pages.home}>your home timeline</Look> has your newest{" "}
            {note}s
            {post.post?.replyId && (
              <>
                , and{" "}
                <Look href={pages.note(post.post.replyId)}>the {note}</Look> its
                replies
              </>
            )}
            .
          </span>
        </p>
      )}
      <Together post={post} usable={usable} tell={tell} />
      <div className="actions">
        {(state === "pending" || state === "failed") && usable && (
          <Link className="button" href={`${pages.scheduled}/${id}`}>
            <Pencil />
            {post.together.length > 1 ? "Change only this one" : "Change"}
          </Link>
        )}
        {state === "failed" && usable && (
          <ActionButton action={() => act("POST", "/retry", { version })}>
            <Send />
            Send it now
          </ActionButton>
        )}
        {state === "unknown" && (
          <ActionButton
            action={() => act("POST", "/resolve", { version, posted: true })}
          >
            <CircleCheck />
            It was posted
          </ActionButton>
        )}
        {state === "posted" && problem && (
          <ActionButton
            action={() => act("POST", "/resolve", { version, posted: true })}
          >
            <Check />I know about this
          </ActionButton>
        )}
        {state === "unknown" && usable && (
          <ActionButton
            action={() => act("POST", "/resolve", { version, posted: false })}
          >
            <Send />
            {now !== null && when > now
              ? "It was not posted: send it at its time"
              : "It was not posted: send it now"}
          </ActionButton>
        )}
        {(state === "pending" || state === "failed" || state === "unknown") && (
          <ConfirmButton
            label={
              state !== "pending"
                ? "Discard"
                : post.together.length > 1
                  ? "Cancel only this one"
                  : "Cancel the post"
            }
            icon={<Trash2 />}
            destroys
            question={
              state === "pending" ? "Cancel this post?" : "Discard this post?"
            }
            action={cancel}
          >
            <p>
              Its text is deleted.{" "}
              {account.can.keepsFiles &&
                "Files stay in the drive of the account."}
            </p>
          </ConfirmButton>
        )}
      </div>
    </li>
  );
}

function Look({ href, children }: { href: string; children: ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noreferrer">
      {children}
    </a>
  );
}

const audienceOf = ({ note, visibilities }: Vocabulary, v: Visibility) =>
  // "Home" alone would not be understood here.
  v === "home" && note === "note" ? "Home timelines" : visibilities[v];

/** What is posted, as it was written. */
function Content({
  post: { post, files, recipients },
}: Pick<ItemProps, "post">) {
  const pages = useAccountPages();
  const words = useWords();
  if (post === null) return null;
  const { replyId, quoteId, poll, cw, text } = post;
  const about = replyId || quoteId;
  const Audience = audienceIcons[post.visibility];
  const names = recipients.map(
    ({ username, host }) => `@${username}${host && `@${host}`}`,
  );
  return (
    <>
      {cw && (
        <p className="with-sign">
          <EyeOff />
          <span>
            Content warning: <bdi>{cw}</bdi>
          </span>
        </p>
      )}
      {text && <p className="scheduled-text">{text}</p>}
      <p className="facts">
        <span>
          <Audience />
          <span>
            {audienceOf(words, post.visibility)}
            {names.length > 0 &&
              ` ${post.visibility === "specified" ? "to" : "- tells"} ${names.join(", ")}`}
          </span>
        </span>
        {post.localOnly && (
          <span>
            <MapPinHouse />
            only on this server
          </span>
        )}
        {files.length > 0 && (
          <span>
            <Paperclip />
            {files.length === 1 ? "1 file" : `${files.length} files`}
          </span>
        )}
        {poll && (
          <span>
            <ChartColumn />
            with a poll
          </span>
        )}
        {about && (
          <span>
            {replyId ? <Reply /> : <Quote />}
            <span>
              {replyId ? "replies to " : "quotes "}
              <Link href={pages.note(about)}>a {words.note}</Link>
            </span>
          </span>
        )}
      </p>
    </>
  );
}
