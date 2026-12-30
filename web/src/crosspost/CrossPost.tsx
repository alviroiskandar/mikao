import {
  ChevronDown,
  CircleAlert,
  CircleCheck,
  CircleHelp,
  Clock,
  Paperclip,
  Pencil,
  RotateCcw,
  Trash2,
  TriangleAlert,
  Users,
} from "lucide-react";
import { type ReactNode, useEffect, useId, useState } from "react";

import { Avatar } from "../Avatar";
import { accountPath, hueOf } from "../accounts";
import { ActionButton } from "../Form";
import { Link } from "../Link";
import { type Draft, keyOfFile } from "../notes/draft";
import { lengthOf } from "../notes/length";
import type { Account } from "../pagedata.gen";
import { Named } from "./Named";
import { SaveChoice, Sets, useSets } from "./Sets";
import "./crosspost.css";
import { type Sign, signsOf, standsInTheWay } from "./signs";
import { canBeSent, isDone, isUnknown, type Target, whyNot } from "./state";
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
 * Chooses which other accounts post the draft too, and shows what there is to
 * know of each. Everything is in the flow of the page, so that it also fits into
 * a narrow column.
 */
export function CrossPost({ cross, draft, discard }: SlotProps) {
  if (!cross.possible) return null;
  const { targets } = cross.cross;
  return (
    <section className="crosspost" aria-label="Other accounts">
      <Choice cross={cross} draft={draft} />
      {cross.active && (
        <>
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
function Choice({ cross, draft }: Props) {
  const { targets } = cross.cross;
  const begun = targets.some(({ outcome }) => outcome !== null);
  const [open, setOpen] = useState(false);
  // What became of it must not be out of sight, but its author can close it.
  useEffect(() => {
    if (begun) setOpen(true);
  }, [begun]);
  return (
    <details
      className="crosspost-choice"
      open={open}
      onToggle={(event) => {
        // Those of the dialogs inside come here, too.
        if (event.target === event.currentTarget) {
          setOpen(event.currentTarget.open);
        }
      }}
    >
      <summary>
        <Users />
        <span>Post from other accounts too</span>
        {!open && cross.active && <Summary cross={cross} draft={draft} />}
        <ChevronDown className="chevron" />
      </summary>
      {open && <Accounts cross={cross} draft={draft} />}
    </details>
  );
}

/** Who posts it, and how many of them have something to say. */
function Summary({ cross, draft }: Props) {
  const { all } = cross;
  const { targets } = cross.cross;
  const accountOf = ({ id }: Target) => all.find((one) => one.id === id);
  const signs = targets
    .map((target) => signsOf(target, accountOf(target), cross, draft)[0])
    .filter((sign) => sign?.level === "bad" || sign?.level === "warning");
  const most = signs.find((sign) => sign?.level === "bad") ?? signs[0];
  return (
    <>
      <span className="crosspost-faces">
        {targets.slice(1, 1 + maxFaces).map((target) => (
          <Avatar key={target.id} url={accountOf(target)?.avatarUrl ?? ""} />
        ))}
        {targets.length - 1 > maxFaces && (
          <small>+{targets.length - 1 - maxFaces}</small>
        )}
        <span className="visually-hidden">
          {targets.length - 1} chosen
          {signs.length > 0 && `, ${signs.length} with something to look at`}
        </span>
      </span>
      {most && (
        <span className={`sign ${most.level}`} aria-hidden="true">
          <SignIcon level={most.level} />
          {signs.length}
        </span>
      )}
    </>
  );
}

/** How many photos fit beside the title on a phone. */
const maxFaces = 3;

function Accounts({ cross, draft }: Props) {
  const { account, all } = cross;
  const { targets } = cross.cross;
  const saved = useSets();
  const full = targets.length >= mostTargets;
  const [first] = targets;
  const others = all.filter(({ id }) => id !== account.id);
  const targetOf = (id: string) => targets.find((target) => target.id === id);
  return (
    <>
      <Sets cross={cross} saved={saved} />
      <ul className="crosspost-accounts">
        {/* It always posts, so it is here only if there is something to say. */}
        {first &&
          cross.active &&
          signsOf(first, account, cross, draft).length > 0 && (
            <Row account={account} target={first} cross={cross} draft={draft} />
          )}
        {others.map((other) => (
          <Row
            key={other.id}
            account={other}
            target={targetOf(other.id)}
            full={full}
            cross={cross}
            draft={draft}
          />
        ))}
        {targets
          .filter(({ id }) => !all.some((one) => one.id === id))
          .map((target) => (
            <Row key={target.id} target={target} cross={cross} draft={draft} />
          ))}
      </ul>
      {full && <p>That is as many as can post together.</p>}
      {targets.length > 1 && (
        <>
          <SaveChoice cross={cross} saved={saved} />
          <p className="muted">
            <small>
              Who follows several of these accounts sees it several times, and
              everybody can tell that they belong together.
            </small>
          </p>
        </>
      )}
    </>
  );
}

interface RowProps extends Props {
  /** Undefined if it is not connected any more. */
  account?: Account;
  /** Undefined if it does not post the draft. */
  target?: Target | undefined;
  /** Whether no more accounts can be chosen. */
  full?: boolean;
}

/** One account: chosen or not, what there is to know, and its details. */
function Row({ account, target, full = false, cross, draft }: RowProps) {
  const id = useId();
  /** What the reader wants, as long as the outcome stays the same. */
  const [wanted, setWanted] = useState<{
    open: boolean;
    outcome: Target["outcome"];
  } | null>(null);
  const isPage = account?.id === cross.account.id;
  const name = account?.address ?? "An account that was removed";
  const signs = target ? signsOf(target, account, cross, draft) : [];
  const outcome = target?.outcome ?? null;
  // It waits for a decision, which nobody should have to look for.
  const open =
    target !== undefined &&
    (wanted?.outcome === outcome ? wanted.open : isUnknown(target));
  const reason = target || !account ? "" : whyNot(account);
  const chosen = cross.cross.targets.slice(1).map(({ id }) => id);
  const choose = () => {
    const mine = target?.id ?? account?.id ?? "";
    cross.choose(
      target ? chosen.filter((one) => one !== mine) : [...chosen, mine],
    );
    setWanted(null);
  };
  const shown = account ? <Named account={account} /> : <span>{name}</span>;
  return (
    <li
      className={`${account ? hueOf(account, cross.all) : ""} ${target ? "chosen" : ""}`}
      aria-label={name}
    >
      <div className="crosspost-row">
        {isPage ? (
          <span className="crosspost-pick">{shown}</span>
        ) : (
          <label className="crosspost-pick">
            <input
              type="checkbox"
              checked={target !== undefined}
              disabled={target ? !canBeSent(target) : reason !== "" || full}
              aria-label={name}
              aria-describedby={id}
              onChange={choose}
            />
            {shown}
          </label>
        )}
        <span id={id} className="crosspost-signs">
          {signs[0] && (
            <span className={`sign ${signs[0].level}`}>
              <SignIcon level={signs[0].level} />
              {signs[0].short}
              {signs.length > 1 && (
                <>
                  {" "}
                  <span aria-hidden="true">+{signs.length - 1}</span>
                  <span className="visually-hidden">
                    ,{" "}
                    {signs
                      .slice(1)
                      .map(({ short }) => short)
                      .join(", ")}
                  </span>
                </>
              )}
            </span>
          )}
          {reason && <small>{reason}</small>}
        </span>
        {target && (
          <button
            type="button"
            className="plain crosspost-expand"
            aria-expanded={open}
            aria-label={`Details of ${name}`}
            onClick={() => setWanted({ open: !open, outcome })}
          >
            <ChevronDown className="chevron" />
          </button>
        )}
      </div>
      {target && open && (
        <Details
          target={target}
          account={account}
          signs={signs}
          cross={cross}
          draft={draft}
        />
      )}
    </li>
  );
}

function SignIcon({ level }: { level: Sign["level"] }) {
  const icons = {
    bad: CircleAlert,
    warning: TriangleAlert,
    waiting: Clock,
    good: CircleCheck,
  };
  const Icon = icons[level];
  return <Icon />;
}

interface DetailsProps extends Props {
  target: Target;
  account: Account | undefined;
  signs: Sign[];
}

function Details({ target, account, signs, cross, draft }: DetailsProps) {
  const isPage = target.id === cross.account.id;
  return (
    <div className="crosspost-details">
      {signs
        .filter(({ text }) => text !== "")
        .map(({ level, text }) => (
          <Says
            key={text}
            sign={<SignIcon level={level} />}
            problem={level === "bad"}
          >
            {text}
          </Says>
        ))}
      {account && isDone(target) && (
        <p>
          {target.outcome === "scheduled"
            ? "It is scheduled."
            : "It is posted."}{" "}
          <Shown target={target} base={accountPath(account)} />
        </p>
      )}
      {account && isUnknown(target) && (
        <Unknown target={target} account={account} cross={cross} />
      )}
      {account && canBeSent(target) && (
        <>
          {!isPage && (
            <OwnText
              target={target}
              account={account}
              cross={cross}
              draft={draft}
            />
          )}
          {draft.files.length > 0 && cross.limits[target.id]?.sensitive && (
            <small>
              Its files are marked as sensitive, as the settings of the account
              on its server say.
            </small>
          )}
          <GivenLanguage target={target} cross={cross} draft={draft} />
        </>
      )}
    </div>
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
function GivenLanguage({ target, cross, draft }: Props & { target: Target }) {
  const language = cross.limits[target.id]?.language;
  if (!language || draft.language) return null;
  return (
    <small>
      Its language is given as {language}, as the settings of the account on its
      server say.
    </small>
  );
}

interface OwnTextProps extends Props {
  target: Target;
  account: Account;
}

function OwnText({ target, account, cross, draft }: OwnTextProps) {
  const { text, id } = target;
  if (text === null) {
    return (
      <div className="actions">
        <button
          type="button"
          aria-label={`Another text for ${account.address}`}
          onClick={() => cross.write(id, draft.text)}
        >
          <Pencil />
          Write another text
        </button>
      </div>
    );
  }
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

interface UnknownProps {
  target: Target;
  account: Account;
  cross: CrossPosting;
}

/** Leaves it to the author to find out whether an account has posted. */
function Unknown({ target, account, cross }: UnknownProps) {
  const base = accountPath(account);
  return (
    <div className="notice">
      <p>
        <strong>It may have been posted or not.</strong> {target.message} mikao
        does not send it again by itself. Please look first:{" "}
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

/** Says beside the button why nothing can be sent, or why that may fail. */
export function CrossProblem({ cross, draft }: Props) {
  const text = cross.active ? standsInTheWay(cross, draft) : "";
  return (
    <div className="crosspost-problem" role="status">
      {text && (
        <Says sign={<CircleAlert />} problem>
          {text}
        </Says>
      )}
    </div>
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
              <Says sign={<CircleCheck />}>
                {target.outcome === "scheduled" ? "Scheduled." : "Posted."}{" "}
                <Shown target={target} base={accountPath(account)} />
              </Says>
              {target.message && (
                <Says sign={<TriangleAlert />} problem>
                  {target.message}
                </Says>
              )}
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
