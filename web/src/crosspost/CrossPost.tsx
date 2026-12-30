import {
  CircleAlert,
  CircleCheck,
  CircleHelp,
  Clock,
  Paperclip,
  RotateCcw,
  Trash2,
  TriangleAlert,
  UserMinus,
  Users,
} from "lucide-react";
import { type ReactNode, useState } from "react";

import { accountPath, hueOf } from "../accounts";
import { ActionButton } from "../Form";
import { Address } from "../frame/AccountSwitcher";
import { Link } from "../Link";
import { type Draft, keyOfFile } from "../notes/draft";
import { lengthOf } from "../notes/length";
import type { Account } from "../pagedata.gen";
import { Sets } from "./Sets";
import "./crosspost.css";
import {
  canBeSent,
  isDone,
  isOnItsWay,
  isUnknown,
  type Target,
  whyNot,
} from "./state";
import { type CrossPosting, mostTargets } from "./useCrossPost";

interface Props {
  cross: CrossPosting;
  draft: Draft;
}

interface SlotProps extends Props {
  /** Discards the draft, also if some accounts have not posted it. */
  discard: () => void;
}

/**
 * Chooses which other accounts post the draft too, and shows all that will,
 * with what became of each. Everything is in the flow of the page, so that it
 * also fits into a narrow column.
 */
export function CrossPost({ cross, draft, discard }: SlotProps) {
  if (!cross.possible) return null;
  const { targets } = cross.cross;
  return (
    <section className="crosspost" aria-label="Other accounts">
      <Choice cross={cross} />
      {cross.active && (
        <>
          <p className="crosspost-title">
            <strong>
              {targets.every(isDone) || targets.some(({ outcome }) => outcome)
                ? "What became of it"
                : `These ${targets.length} accounts post it`}
            </strong>
          </p>
          <ul className="crosspost-targets">
            {targets.map((target) => (
              <Row
                key={target.id}
                target={target}
                cross={cross}
                draft={draft}
              />
            ))}
          </ul>
          {cross.objection && (
            <Says sign={<CircleAlert />} problem>
              {cross.objection}
            </Says>
          )}
          <Missing cross={cross} />
          {targets.some(({ outcome }) => outcome === "asked") && (
            <div className="notice">
              <p>
                There was no answer when this was sent. Nothing is posted twice
                if you try again.
              </p>
              <ActionButton action={() => cross.lookUp()}>
                <RotateCcw />
                Look what became of it
              </ActionButton>
            </div>
          )}
          <p>
            <small>
              Who follows several of these accounts sees it several times, and
              everybody can tell that they belong together.
            </small>
          </p>
          {targets.some(isDone) && !targets.every(isDone) && (
            <button type="button" onClick={discard}>
              <Trash2 />
              Leave it at that: discard the draft
            </button>
          )}
          {cross.uploading && <p role="status">{cross.uploading}</p>}
        </>
      )}
    </section>
  );
}

/** What is inside comes with the first look, as somebody can have many accounts. */
function Choice({ cross }: Pick<Props, "cross">) {
  const [open, setOpen] = useState(false);
  return (
    <details
      className="crosspost-choice"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <Users />
        Post from other accounts too
      </summary>
      {open && <Accounts cross={cross} />}
    </details>
  );
}

function Accounts({ cross }: Pick<Props, "cross">) {
  const { account, all } = cross;
  const { targets } = cross.cross;
  const chosen = targets.slice(1).map(({ id }) => id);
  const full = targets.length >= mostTargets;
  return (
    <>
      <Sets cross={cross} />
      <ul>
        {all
          .filter(({ id }) => id !== account.id)
          .map((other) => {
            const on = chosen.includes(other.id);
            const target = targets.find(({ id }) => id === other.id);
            const reason = whyNot(other);
            return (
              <li key={other.id} className={hueOf(other, all)}>
                <label className="switch">
                  <input
                    type="checkbox"
                    checked={on}
                    disabled={
                      on
                        ? target !== undefined && !canBeSent(target)
                        : reason !== "" || full
                    }
                    onChange={() =>
                      cross.choose(
                        on
                          ? chosen.filter((id) => id !== other.id)
                          : [...chosen, other.id],
                      )
                    }
                  />
                  <Named account={other} />
                </label>
                {reason && <small>{reason}</small>}
              </li>
            );
          })}
      </ul>
      {full && <p>That is as many as can post together.</p>}
    </>
  );
}

/** An account by colour and address. The colour alone never says it. */
function Named({ account }: { account: Account }) {
  return (
    <span className="crosspost-name">
      <span className="crosspost-dot" />
      <Address address={account.address} />
    </span>
  );
}

interface RowProps extends Props {
  target: Target;
}

function Row({ target, cross, draft }: RowProps) {
  const { all } = cross;
  const account = all.find(({ id }) => id === target.id);
  const leaveOut = () =>
    cross.choose(
      cross.cross.targets
        .slice(1)
        .map(({ id }) => id)
        .filter((id) => id !== target.id),
    );
  const isFirst = target.id === cross.account.id;
  if (!account) {
    return (
      <li>
        <Says sign={<CircleAlert />} problem>
          An account that is not connected any more.
        </Says>
        <button type="button" onClick={leaveOut}>
          <UserMinus />
          Leave it out
        </button>
      </li>
    );
  }
  const reason = whyNot(account);
  const opinion = cross.opinions[target.id];
  return (
    <li className={hueOf(account, all)} aria-label={account.address}>
      <Named account={account} />
      <Outcome target={target} account={account} cross={cross} />
      {canBeSent(target) && (
        <>
          {reason !== "" && (
            <Says sign={<CircleAlert />} problem>
              It cannot post: {reason}
            </Says>
          )}
          {reason === "" && opinion?.problem && !target.message && (
            <Says sign={<CircleAlert />} problem>
              {opinion.problem}
            </Says>
          )}
          {opinion?.hints.map((hint) => (
            <Says key={hint} sign={<TriangleAlert />}>
              {hint}
            </Says>
          ))}
          {draft.files.length > 0 && cross.limits[target.id]?.sensitive && (
            <small>
              Its files are marked as sensitive, as the settings of the account
              on its server say.
            </small>
          )}
          <GivenLanguage target={target} cross={cross} draft={draft} />
          {!isFirst && <OwnText target={target} cross={cross} draft={draft} />}
          {!isFirst && (
            <div className="actions">
              {target.text === null && (
                <button
                  type="button"
                  aria-label={`Another text for ${account.address}`}
                  onClick={() => cross.write(target.id, draft.text)}
                >
                  Another text
                </button>
              )}
              <button
                type="button"
                aria-label={`Leave out ${account.address}`}
                onClick={leaveOut}
              >
                <UserMinus />
                Leave it out
              </button>
            </div>
          )}
        </>
      )}
    </li>
  );
}

interface SaysProps {
  sign: ReactNode;
  problem?: boolean;
  children: ReactNode;
}

function Says({ sign, problem = false, children }: SaysProps) {
  return (
    <p className={`with-sign ${problem ? "problem" : ""}`}>
      {sign}
      <span>{children}</span>
    </p>
  );
}

/** The server gets a language with each note, which its author should know. */
function GivenLanguage({ target, cross, draft }: RowProps) {
  const language = cross.limits[target.id]?.language;
  if (!language || draft.language) return null;
  return (
    <small>
      Its language is given as {language}, as the settings of the account on its
      server say.
    </small>
  );
}

function OwnText({ target, cross, draft }: RowProps) {
  const { text, id } = target;
  if (text === null) return null;
  const rules = cross.limits[id];
  const limit = rules?.textLimit ?? 0;
  const length = lengthOf(text, draft.cw, rules ?? { urlLength: 0 });
  return (
    <div className="crosspost-text">
      <label className="field">
        <span>Text for this account</span>
        <textarea
          value={text}
          aria-invalid={limit > 0 && length > limit}
          onChange={(event) => cross.write(id, event.target.value)}
        />
      </label>
      <div className="actions">
        <button type="button" onClick={() => cross.write(id, null)}>
          <RotateCcw />
          Use the text above
        </button>
        <small className={limit > 0 && length > limit ? "too-long" : ""}>
          {length}
          {limit > 0 && ` of ${limit}`} characters
          {text === draft.text && ", the same as above"}
        </small>
      </div>
    </div>
  );
}

interface OutcomeProps {
  target: Target;
  account: Account;
  cross: CrossPosting;
}

function Outcome({ target, account, cross }: OutcomeProps) {
  const { outcome, message } = target;
  const base = accountPath(account);
  if (outcome === null) return null;
  if (isDone(target)) {
    return (
      <>
        <Says sign={<CircleCheck />}>
          {outcome === "scheduled" ? "Scheduled." : "Posted."}{" "}
          <Shown target={target} base={base} />
        </Says>
        {message && (
          <Says sign={<TriangleAlert />} problem>
            {message}
          </Says>
        )}
      </>
    );
  }
  if (isOnItsWay(target)) {
    return (
      <Says sign={<Clock />}>
        {outcome === "asked"
          ? "It may be posted, or on its way."
          : "Its server has not answered yet. mikao looks again."}
      </Says>
    );
  }
  if (isUnknown(target)) {
    return (
      <div className="notice">
        <p>
          <strong>It may have been posted or not.</strong> {message} mikao does
          not send it again by itself. Please look first:{" "}
          <a href={`${base}/home`} target="_blank" rel="noreferrer">
            the home timeline
          </a>{" "}
          has the newest posts of this account, and{" "}
          <a href={`${base}/scheduled`} target="_blank" rel="noreferrer">
            its scheduled posts
          </a>{" "}
          what is still to come.
        </p>
        <div className="actions">
          <button type="button" onClick={() => cross.resolve(target.id, true)}>
            <CircleCheck />
            It is there
          </button>
          <button type="button" onClick={() => cross.resolve(target.id, false)}>
            <CircleHelp />
            It is not there: let me send it again
          </button>
        </div>
      </div>
    );
  }
  return (
    <Says sign={<CircleAlert />} problem>
      Not posted. {message}
      {outcome === "not_sent" &&
        !message &&
        "Nothing is wrong with this account."}
    </Says>
  );
}

function Shown({ target, base }: { target: Target; base: string }) {
  if (target.outcome === "scheduled") {
    return <Link href={`${base}/scheduled`}>Show it</Link>;
  }
  if (target.noteId === "") return null;
  return (
    <Link href={`${base}/notes/${encodeURIComponent(target.noteId)}`}>
      Show it
    </Link>
  );
}

/** Asks for files again, which a browser forgets when the page is reloaded. */
function Missing({ cross }: Pick<Props, "cross">) {
  const parts = cross.missing.filter(({ cropped }) => cropped);
  const files = cross.missing.filter(({ cropped }) => !cropped);
  if (cross.missing.length === 0) return null;
  return (
    <div className="notice">
      {parts.map((one) => (
        // Whoever has only the whole photo must not give that away.
        <p key={keyOfFile(one)}>
          The other accounts need a copy of {one.file.name}, which was cropped
          here. The browser no longer has it: remove it, then attach the photo
          again and crop it.
        </p>
      ))}
      {files.length > 0 && (
        <p>
          The other accounts need a copy of these files. The browser has them no
          more since the page was loaded again, so please choose them once more.
        </p>
      )}
      <ul>
        {files.map(({ file }) => (
          <li key={file.id}>
            <label className="tool">
              <Paperclip />
              <span>Choose {file.name}</span>
              <input
                type="file"
                onChange={(event) => {
                  const [chosen] = event.target.files ?? [];
                  const size = cross.cross.sizes[file.id];
                  if (!chosen) return;
                  const other = size !== undefined && size !== chosen.size;
                  event.target.setCustomValidity(
                    other ? "This is another file." : "",
                  );
                  if (other) event.target.reportValidity();
                  else cross.chooseAgain(file.id, chosen);
                  event.target.value = "";
                }}
              />
            </label>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Says what became of the last draft that all accounts are done with. */
export function CrossPosted({ cross }: Pick<Props, "cross">) {
  const { finished, all } = cross;
  if (finished.length === 0) return null;
  return (
    <div className="notice" role="status">
      <ul className="crosspost-targets">
        {finished.map((target) => {
          const account = all.find(({ id }) => id === target.id);
          if (!account) return null;
          return (
            <li key={target.id} className={hueOf(account, all)}>
              <Named account={account} />
              <Outcome target={target} account={account} cross={cross} />
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/** What the button of the composer says when several accounts post. */
export function crossLabel(cross: CrossPosting, later: boolean): string {
  const n = cross.toSend.length;
  const verb = later ? "Schedule" : "Post";
  if (n === 0) return "Nothing is left to send";
  return cross.cross.targets.length === n
    ? `${verb} as ${n} accounts`
    : `${verb} as the ${n === 1 ? "account" : `${n} accounts`} left`;
}
