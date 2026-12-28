import { type ReactNode, useEffect, useRef, useState } from "react";

import { Name } from "../AccountSwitcher";
import { accountApi, useAccounts } from "../accounts";
import { ApiError, send } from "../api";
import { ActionButton, Problem, useReady } from "../Form";
import type {
  Account,
  Composer as ComposerData,
  MisskeyUser,
  NoteFile,
  Posted,
  Target,
  Visibility,
} from "../pagedata.gen";
import { useUnsent } from "../unsent";
import { AttachmentList } from "./Attachments";
import { acct, useAccountPages } from "./account";
import "./composer.css";
import {
  asAnother,
  type Draft,
  type DraftFile,
  draftStorage,
  isEmpty,
  lengthOf,
  newDraft,
  postOf,
} from "./draft";
import { EmojiPicker } from "./EmojiPicker";
import { PollFields } from "./PollFields";
import { useUploads } from "./uploads";

const audiences: Record<Visibility, string> = {
  public: "Public: everybody",
  home: "Home: everybody, but only in home timelines",
  followers: "Followers only",
  specified: "Direct: only the users you choose",
};
const visibilities = Object.keys(audiences) as Visibility[];

/** Misskey's limits. */
const maxFiles = 16;
const maxCw = 100;

interface Props {
  composer: ComposerData;
  /** Runs once the note is posted. The composer is empty again then. */
  posted: (posted: Posted) => void;
  /** Closes the composer. The draft is kept. */
  close?: () => void;
}

/** Writes a note with the account of the page, a reply or a quote. */
export function Composer(props: Props) {
  const { current } = useAccounts();
  if (current === null) return null;
  // Another account gets a composer of its own, whatever else is the same.
  return <Fields key={current.id} account={current} {...props} />;
}

function Fields({
  account,
  composer,
  posted,
  close,
}: Props & { account: Account }) {
  const { target, textLimit, fileLimit } = composer;
  const ready = useReady();
  const [draft, setDraft] = useState(() => newDraft(target));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const running = useRef(false);
  const loaded = useRef(false);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const inPlace = close !== undefined;

  const change = (changes: Partial<Draft>) =>
    setDraft((last) => ({ ...last, ...changes }));

  // biome-ignore lint/correctness/useExhaustiveDependencies: once; the account and the target never change
  useEffect(() => {
    const stored = draftStorage(account, composer).load();
    if (stored) setDraft(stored);
  }, []);
  useEffect(() => {
    if (ready && inPlace) textarea.current?.focus();
  }, [ready, inPlace]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only the draft changes
  useEffect(() => {
    // The first time, the draft that is stored has not been read yet.
    if (loaded.current) draftStorage(account, composer).save(draft);
    loaded.current = true;
  }, [draft]);

  const {
    uploads,
    add,
    remove,
    busy: uploading,
  } = useUploads(account, fileLimit, (file: NoteFile) =>
    setDraft((last) => ({
      ...last,
      files: [
        ...last.files,
        { file, description: file.description, sensitive: file.sensitive },
      ],
    })),
  );
  useUnsent(uploading || !isEmpty(draft));

  function attach(files: File[]) {
    const room = maxFiles - draft.files.length - uploads.length;
    add(files.slice(0, Math.max(room, 0)));
    setError(
      files.length > room ? `A note can have ${maxFiles} files at most.` : "",
    );
  }

  function insert(text: string) {
    const field = textarea.current;
    const start = field?.selectionStart ?? draft.text.length;
    const end = field?.selectionEnd ?? start;
    change({ text: draft.text.slice(0, start) + text + draft.text.slice(end) });
    requestAnimationFrame(() => {
      field?.focus();
      field?.setSelectionRange(start + text.length, start + text.length);
    });
  }

  /** The server has to know what was written about the files since. */
  async function describeFiles() {
    const files: DraftFile[] = [];
    for (const { file, description, sensitive } of draft.files) {
      const same =
        file.description === description && file.sensitive === sensitive;
      files.push({
        description,
        sensitive,
        file: same
          ? file
          : await send<NoteFile>(
              "PUT",
              `${accountApi(account)}/files/${encodeURIComponent(file.id)}`,
              { description, sensitive },
            ),
      });
    }
    return files;
  }

  async function submit() {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    let sending = draft;
    /** Whether the note itself was asked for, and not only its files. */
    let asked = false;
    try {
      sending = { ...draft, files: await describeFiles() };
      // Written down first: if the page goes now, the draft must not look
      // as if it had never been sent.
      sending.sentAt ??= Date.now();
      draftStorage(account, composer).save(sending);
      setDraft(sending);
      asked = true;
      const answer = await send<Posted>(
        "POST",
        `${accountApi(account)}/notes`,
        {
          key: sending.key,
          connection: account.id,
          post: postOf(sending, target),
        },
      );
      draftStorage(account, composer).remove(sending);
      setDraft(newDraft(target));
      setPicking(false);
      posted(answer);
    } catch (caught) {
      const code = caught instanceof ApiError ? caught.code : "";
      if (asked) {
        setDraft({
          ...sending,
          unknown: code === "outcome_unknown" || code === "key_used",
          // Another answer says that this time nothing was posted. It says
          // nothing about an earlier time that had no answer.
          sentAt: withoutAnswer.includes(code) ? sending.sentAt : draft.sentAt,
        });
      }
      if (!(caught instanceof ApiError)) throw caught;
      setError(
        code === "not_logged_in"
          ? `You are not logged in any more. ${
              draft.sentAt === null
                ? "Nothing was posted."
                : "This may have been posted when you sent it before: look at your notes first."
            } Your text is still on this page, but no longer kept as a draft: copy it if you need it, then log in again.`
          : asked
            ? caught.message
            : `The note was not sent, as the descriptions of its files could not be saved. ${caught.message}`,
      );
    } finally {
      running.current = false;
      setBusy(false);
    }
  }

  const { visibility, cw, poll, localOnly, sentAt, unknown } = draft;
  const length = lengthOf(draft.text);
  const tooLong = textLimit > 0 && length > textLimit;
  const id = target?.note.id ?? "new";
  return (
    <form
      className="composer"
      method="post"
      aria-label={labelOf(target)}
      aria-busy={busy}
      onSubmit={(event) => {
        event.preventDefault();
        if (!unknown) void submit();
      }}
    >
      <p>
        {labelOf(target)} as <Name account={account} />
      </p>
      <fieldset disabled={!ready || busy}>
        {target && <About target={target} />}
        {cw !== null && (
          <label className="field">
            <span>Content warning</span>
            <input
              type="text"
              value={cw}
              maxLength={maxCw}
              autoComplete="off"
              required
              onChange={(event) => change({ cw: event.target.value })}
            />
          </label>
        )}
        <div className="field">
          <label htmlFor={`text-${id}`}>Text</label>
          <textarea
            id={`text-${id}`}
            ref={textarea}
            className="composer-text"
            value={draft.text}
            aria-invalid={tooLong}
            aria-describedby={`length-${id}`}
            onChange={(event) => change({ text: event.target.value })}
            onPaste={(event) => {
              const files = [...event.clipboardData.files];
              if (files.length === 0) return;
              event.preventDefault();
              attach(files);
            }}
          />
          <small id={`length-${id}`} className={tooLong ? "too-long" : ""}>
            {length}
            {textLimit > 0 && ` of ${textLimit}`} characters
          </small>
        </div>
        {poll && <PollFields poll={poll} change={(poll) => change({ poll })} />}
        <AttachmentList
          files={draft.files}
          uploads={uploads}
          change={(files) => change({ files })}
          remove={remove}
        />
        <div className="actions">
          <label className="field">
            <span>Attach files</span>
            <input
              type="file"
              multiple
              onChange={(event) => {
                attach([...(event.target.files ?? [])]);
                // The same file can be chosen again.
                event.target.value = "";
              }}
            />
          </label>
          <button
            type="button"
            aria-expanded={picking}
            onClick={() => setPicking(!picking)}
          >
            Emoji
          </button>
          <Switch
            label="Content warning"
            checked={cw !== null}
            change={(on) => change({ cw: on ? "" : null })}
          />
          <Switch
            label="Poll"
            checked={poll !== null}
            change={(on) =>
              change({
                poll: on
                  ? { choices: ["", ""], multiple: false, openFor: 0 }
                  : null,
              })
            }
          />
        </div>
        {picking && <EmojiPicker account={account} pick={insert} />}
        <label className="field">
          <span>Who can see it</span>
          <select
            value={visibility}
            onChange={(event) =>
              change({ visibility: event.target.value as Visibility })
            }
          >
            {(target?.visibilities ?? visibilities).map((name) => (
              <option key={name} value={name}>
                {audiences[name]}
              </option>
            ))}
          </select>
        </label>
        {visibility === "specified" && (
          <Recipients
            account={account}
            target={target}
            chosen={draft.recipients}
            change={(recipients) => change({ recipients })}
          />
        )}
        <Switch
          label="Only on this server"
          checked={localOnly || target?.localOnly === true}
          disabled={target?.localOnly === true}
          change={(localOnly) => change({ localOnly })}
        />
        {error && <Problem text={error} />}
        {unknown ? (
          <Unknown
            target={target}
            discard={() => {
              draftStorage(account, composer).remove(draft);
              setDraft(newDraft(target));
              setError("");
            }}
            again={() => {
              setDraft(asAnother(draft));
              setError("");
            }}
          />
        ) : (
          <>
            {sentAt !== null && !busy && (
              <p>
                There was no answer when this was sent, so it may be posted
                already. You can safely send it again: mikao posts this draft
                only once.
              </p>
            )}
            <div className="actions">
              <button
                type="submit"
                disabled={uploading || tooLong || isEmpty(draft)}
              >
                Post as {account.address}
              </button>
              {close && (
                <button type="button" onClick={close}>
                  Close
                </button>
              )}
            </div>
          </>
        )}
      </fieldset>
    </form>
  );
}

/** Codes after which the note may be posted, and asking again is safe. */
const withoutAnswer = [
  "unreachable",
  "unknown",
  "still_sending",
  "outcome_unknown",
  "key_used",
];

export const labelOf = (target: Target | null) =>
  target === null ? "New note" : target.quote ? "Quote" : "Reply";

/** Says to whom a reply goes, as an author's name may be anybody's. */
function About({ target: { note, quote } }: { target: Target }) {
  const name = `@${acct(note.author.username, note.author.host)}`;
  return (
    <p>
      {quote ? "Quotes a note by " : "Goes to "}
      <strong>{name}</strong>
      {!quote && note.channel && (
        <>
          , in the channel <bdi>{note.channel}</bdi>, where everybody can read
          it
        </>
      )}
      .
    </p>
  );
}

interface SwitchProps {
  label: string;
  checked: boolean;
  disabled?: boolean;
  change: (on: boolean) => void;
}

function Switch({ label, checked, disabled = false, change }: SwitchProps) {
  return (
    <label className="switch">
      <input
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(event) => change(event.target.checked)}
      />
      {label}
    </label>
  );
}

interface RecipientsProps {
  account: Account;
  target: Target | null;
  chosen: Draft["recipients"];
  change: (recipients: Draft["recipients"]) => void;
}

/** Those who get a direct note. */
function Recipients({ account, target, chosen, change }: RecipientsProps) {
  const [name, setName] = useState("");
  /** Misskey adds the one who is replied to in any case. */
  const isFixed = (id: string) =>
    target !== null && !target.quote && target.note.author.id === id;

  async function add() {
    if (name.trim() === "") return;
    const query = `?name=${encodeURIComponent(name)}`;
    const { id, username, host } = await send<MisskeyUser>(
      "GET",
      `${accountApi(account)}/recipients${query}`,
    );
    if (!chosen.some((user) => user.id === id)) {
      change([...chosen, { id, username, host }]);
    }
    setName("");
  }

  return (
    <div>
      <p>
        {chosen.length === 0
          ? "Nobody but you will see it, apart from users whom the text mentions."
          : "It goes to these users, and to those whom the text mentions:"}
      </p>
      <ul className="recipients">
        {chosen.map(({ id, username, host }) => {
          const user = `@${acct(username, host)}`;
          return (
            <li key={id}>
              {user}{" "}
              {!isFixed(id) && (
                <button
                  type="button"
                  aria-label={`Remove ${user}`}
                  onClick={() =>
                    change(chosen.filter((other) => other.id !== id))
                  }
                >
                  Remove
                </button>
              )}
            </li>
          );
        })}
      </ul>
      {target !== null && target.omitted > 0 && (
        <p>
          {target.omitted} more who got the other note will not get this one.
        </p>
      )}
      <div className="actions">
        <label className="field">
          <span>Add a user</span>
          <input
            type="text"
            value={name}
            placeholder="@user@server"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            onChange={(event) => setName(event.target.value)}
            onKeyDown={(event) => {
              // It would send the note.
              if (event.key === "Enter") event.preventDefault();
            }}
          />
        </label>
        <ActionButton action={add}>Add</ActionButton>
      </div>
    </div>
  );
}

interface UnknownProps {
  target: Target | null;
  discard: () => void;
  again: () => void;
}

/** Leaves it to the reader to find out whether a note was posted. */
function Unknown({ target, discard, again }: UnknownProps) {
  const pages = useAccountPages();
  const look = (href: string, text: ReactNode) => (
    <a href={href} target="_blank" rel="noreferrer">
      {text}
    </a>
  );
  return (
    <div className="notice">
      <p>
        <strong>This may have been posted or not.</strong> mikao does not send
        it again by itself. Please look first:{" "}
        {look(pages.home, "your home timeline")} has your newest notes
        {target && !target.quote && (
          <>, and {look(pages.note(target.note.id), "the note")} its replies</>
        )}
        .
      </p>
      <div className="actions">
        <button type="button" onClick={discard}>
          It was posted: discard the draft
        </button>
        <button type="button" onClick={again}>
          It was not posted: let me send it again
        </button>
      </div>
    </div>
  );
}
