import { type ReactNode, useId, useState } from "react";

import { Link } from "../Link";
import type {
  Filtered,
  MisskeyUser,
  Note as NoteData,
  NoteRef,
  QuoteState,
} from "../pagedata.gen";
import { useWords } from "../words";
import { acct, useAccountPages } from "./account";
import { plainContent, Text } from "./Content";
import { External } from "./External";
import { Media } from "./Media";
import { PlainMfm } from "./Mfm";
import "./notes.css";
import { Time } from "../Time";
import { count, OpenPoll, Poll } from "./Poll";
import { Reactions } from "./Reactions";
import { webUrl } from "./url";

interface Props {
  note: NoteData;
  /** Shows a long text in full, for the page of a single note. */
  open?: boolean;
  /** Whether the note it replies to shows above it. */
  withReply?: boolean;
  /**
   * Makes the buttons for a note. In a renote without a text of its own,
   * it gets the original, which is what one replies or reacts to, and the
   * renote. If the original is missing, it gets the renote as both.
   */
  actions?: (note: NoteData, renote?: NoteData) => ReactNode;
}

/** A note, or a renote with its original. */
export function Note({ note, ...props }: Props) {
  const { renote } = note;
  const words = useWords();
  if (renote === null || !isPureRenote(note)) {
    return <Original note={note} {...props} />;
  }
  return (
    <div className="renote">
      <p className="note-context">
        <Name user={note.author} /> {words.renoted}{" "}
        <Time value={note.createdAt} /> <Markers note={note} />
      </p>
      {/* A renote of a mere renote does not exist in Misskey. */}
      {renote.note !== null && !isPureRenote(renote.note) ? (
        <Original note={renote.note} renotedBy={note} {...props} />
      ) : (
        <>
          <Missing reference={renote} what={`${words.renoted} ${words.note}`} />
          <footer>{props.actions?.(note, note)}</footer>
        </>
      )}
    </div>
  );
}

const isPureRenote = (note: NoteData) =>
  note.renote !== null &&
  note.content === undefined &&
  note.reply === null &&
  !note.hidden &&
  note.cw === null &&
  note.text === "" &&
  note.files.length === 0 &&
  !note.hasPoll;

// Characters of a text that show at first. They limit what a page costs.
const startLength = 1500;
const embeddedStartLength = 500;

interface OriginalProps extends Props {
  /** The renote that has the note, if it has no text of its own. */
  renotedBy?: NoteData;
}

function Original(props: OriginalProps) {
  return (
    <Unfiltered note={props.note}>
      <Unhidden {...props} />
    </Unfiltered>
  );
}

function Unhidden({
  note,
  open = false,
  withReply = true,
  actions,
  renotedBy,
}: OriginalProps) {
  const label = useId();
  const words = useWords();
  const original = webUrl(note.url);
  return (
    <article className="note" aria-labelledby={label}>
      {withReply && note.reply && (
        <Reference
          reference={note.reply}
          what={`${words.note} this replies to`}
        />
      )}
      <Header note={note} label={label} />
      <Body note={note} length={startLength} open={open} votes>
        {note.renote && (
          <Reference reference={note.renote} what={`quoted ${words.note}`} />
        )}
        {note.quoteState && <NoQuote state={note.quoteState} />}
      </Body>
      <Reactions reactions={note.reactions} />
      <footer>
        {note.repliesCount > 0 && (
          <span>
            {note.repliesCount} {note.repliesCount === 1 ? "reply" : "replies"}
          </span>
        )}
        {note.renotesCount > 0 && (
          <span>
            {count(note.renotesCount, words.renote)}
            {note.renoted && " (one is yours)"}
          </span>
        )}
        {original && (
          <External url={original}>Open on {original.host}</External>
        )}
        {actions?.(note, renotedBy)}
      </footer>
    </article>
  );
}

/**
 * Covers a note that matches filters of the account until the reader asks for
 * it. Of one that they hide for good, there is only its place.
 */
function Unfiltered({
  note,
  children,
}: {
  note: NoteData;
  children: ReactNode;
}) {
  const [shown, setShown] = useState(false);
  const pages = useAccountPages();
  const words = useWords();
  const { filtered } = note;
  if (!filtered) return children;
  if (filtered.hidden) {
    return (
      <p className="note-context filtered">
        <Reason filtered={filtered} /> hides this {words.note}.{" "}
        <Link href={pages.note(note.id)}>Go to it</Link>
      </p>
    );
  }
  // Nothing of it is rendered before, so that nothing is loaded.
  return (
    <>
      <p className="note-context filtered">
        This {words.note} matches <Reason filtered={filtered} />.{" "}
        <button
          type="button"
          aria-expanded={shown}
          onClick={() => setShown(!shown)}
        >
          {shown ? "Hide it" : "Show it"}
        </button>
      </p>
      {shown && children}
    </>
  );
}

function Reason({ filtered: { by } }: { filtered: Filtered }) {
  return (
    <>
      your filter <bdi lang="">{by.join(", ")}</bdi>
    </>
  );
}

const quoteStates: Record<QuoteState, (note: string) => string> = {
  pending: (note) =>
    `It quotes a ${note} whose author has not agreed to that yet.`,
  refused: (note) => `It quotes a ${note} whose author does not agree to that.`,
  deleted: (note) => `It quotes a ${note} that was deleted.`,
  muted: (note) =>
    `It quotes a ${note} by somebody whom this account mutes or blocks.`,
  unavailable: (note) => `It quotes a ${note} that this account cannot see.`,
};

function NoQuote({ state }: { state: QuoteState }) {
  const { note } = useWords();
  return <p className="note-context">{quoteStates[state]?.(note)}</p>;
}

interface ReferenceProps {
  reference: NoteRef;
  /** Names the note, such as "quoted note". */
  what: string;
}

interface EmbeddedProps {
  note: NoteData;
  what: string;
}

/** A note inside another one. What it refers to itself is only linked. */
function Embedded(props: EmbeddedProps) {
  return (
    <Unfiltered note={props.note}>
      <UnhiddenEmbedded {...props} />
    </Unfiltered>
  );
}

function UnhiddenEmbedded({ note, what }: EmbeddedProps) {
  const label = useId();
  const words = useWords();
  const { reply, renote } = note;
  return (
    <article className="note embedded" aria-labelledby={label}>
      <Header note={note} label={label} />
      {reply && (
        <Missing reference={reply} what={`${words.note} this replies to`} />
      )}
      <Body note={note} length={embeddedStartLength} open={false}>
        {renote && <Missing reference={renote} what={`quoted ${words.note}`} />}
        {note.quoteState && <NoQuote state={note.quoteState} />}
      </Body>
      <span className="visually-hidden">End of the {what}</span>
    </article>
  );
}

function Reference({ reference, what }: ReferenceProps) {
  return reference.note ? (
    <Embedded note={reference.note} what={what} />
  ) : (
    <Missing reference={reference} what={what} />
  );
}

/** Stands for a note that is not shown. */
function Missing({ reference, what }: ReferenceProps) {
  const pages = useAccountPages();
  return (
    <p className="note-context">
      {reference.deleted ? (
        `The ${what} was deleted.`
      ) : (
        <Link href={pages.note(reference.id)}>Show the {what}</Link>
      )}
    </p>
  );
}

function Header({ note, label }: { note: NoteData; label: string }) {
  const { author } = note;
  const pages = useAccountPages();
  const avatar = webUrl(author.avatarUrl);
  return (
    <header className="note-header">
      {avatar ? (
        <img
          className="avatar"
          src={avatar.href}
          alt=""
          width="44"
          height="44"
          loading="lazy"
          decoding="async"
          referrerPolicy="no-referrer"
        />
      ) : (
        <span className="avatar" />
      )}
      <div>
        <span id={label}>
          <Name user={author} />
        </span>{" "}
        <bdi className="muted">@{acct(author.username, author.host)}</bdi>
        {author.isBot && <span className="marker">Bot</span>}
      </div>
      <div className="muted">
        <Link href={pages.note(note.id)}>
          <Time value={note.createdAt} />
        </Link>{" "}
        {note.editedAt && (
          <span>
            (edited <Time value={note.editedAt} />){" "}
          </span>
        )}
        <Markers note={note} />
      </div>
    </header>
  );
}

/** The name of a user, which leads to their profile. */
export function Name({ user }: { user: MisskeyUser }) {
  const pages = useAccountPages();
  return (
    <Link className="name" href={pages.user(user.username, user.host)}>
      <PlainMfm text={user.name || user.username} emojis={user.emojis} />
    </Link>
  );
}

function Markers({ note }: { note: NoteData }) {
  const { visibilities } = useWords();
  return (
    <>
      <span className="marker">{visibilities[note.visibility]}</span>
      {note.localOnly && <span className="marker">Local only</span>}
      {note.channel && (
        <span className="marker">
          Channel: <bdi lang="">{note.channel}</bdi>
        </span>
      )}
    </>
  );
}

interface BodyProps {
  note: NoteData;
  length: number;
  open: boolean;
  /** Whether one can vote in the poll of the note here. */
  votes?: boolean;
  /** Belongs to the content that a content warning hides. */
  children: ReactNode;
}

function Body({ note, length, open, votes, children }: BodyProps) {
  const [shown, setShown] = useState(false);
  const { cw, text, content: tree, emojis, files, poll, author } = note;
  if (note.hidden) {
    return (
      <p className="muted">
        The author does not let this account see the note.
      </p>
    );
  }
  const markup = { emojis, host: author.host, length, open };
  const content = () => (
    <>
      {text !== "" && <Text text={text} content={tree} {...markup} />}
      <Media files={files} />
      {poll &&
        (votes ? (
          <OpenPoll note={note} poll={poll} />
        ) : (
          <Poll poll={poll} emojis={emojis} />
        ))}
      {note.hasPoll && !poll && <p className="muted">It has a poll.</p>}
      {children}
    </>
  );
  if (cw === null) return content();
  // What is hidden is not rendered, so that nothing of it is loaded.
  return (
    <>
      {cw === "" ? (
        <p>Content warning</p>
      ) : (
        // Of a text without Misskey's markup, the warning has none either.
        <Text text={cw} content={tree && plainContent(cw)} {...markup} />
      )}
      <button
        type="button"
        aria-expanded={shown}
        onClick={() => setShown(!shown)}
      >
        {shown ? "Hide content" : `Show content (${summary(note)})`}
      </button>
      {shown && content()}
    </>
  );
}

function summary({ text, files, hasPoll, renote }: NoteData): string {
  const parts = [
    text && count(Array.from(text).length, "character"),
    files.length > 0 && count(files.length, "file"),
    hasPoll && "poll",
    renote && "quote",
  ];
  return parts.filter(Boolean).join(", ") || "empty";
}
