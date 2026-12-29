import {
  CalendarClock,
  ChartColumn,
  EyeOff,
  type LucideIcon,
  Paperclip,
  Quote,
  Reply,
  Save,
  Send,
  SmilePlus,
  UserRoundPlus,
  X,
} from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { Acting } from "../Acting";
import { useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import { CrossPost, CrossPosted, crossLabel } from "../crosspost/CrossPost";
import { EditAll, useEditAll } from "../crosspost/EditAll";
import { useCrossPost } from "../crosspost/useCrossPost";
import { ActionButton, Problem, useReady } from "../Form";
import { Address } from "../frame/AccountSwitcher";
import type {
  Account,
  Composer as ComposerData,
  LocalNotes,
  MisskeyUser,
  NoteFile,
  Posted,
  ScheduledPost,
  Target,
  Visibility,
} from "../pagedata.gen";
import { TimeField } from "../scheduled/TimeField";
import { chosen, nextHour, scheduleOf } from "../scheduled/time";
import { useUnsent } from "../unsent";
import { AttachmentList } from "./Attachments";
import { acct, useAccountPages } from "./account";
import { audienceIcons } from "./audience";
import "./composer.css";
import {
  asAnother,
  type Draft,
  type DraftFile,
  draftOf,
  draftStorage,
  isEmpty,
  lengthOf,
  newDraft,
  planOf,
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

interface Props {
  composer: ComposerData;
  /** Runs once the note is posted. The composer is empty again then. */
  posted: (posted: Posted) => void;
  /** Runs once the note is scheduled or, if there is an edited, saved. */
  scheduled: (post: ScheduledPost) => void;
  /** The scheduled post to change, if it is no new note. */
  edited?: ScheduledPost;
  /** Whether all that were scheduled with edited are changed too. */
  editsAll?: boolean;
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
  scheduled,
  edited,
  editsAll = false,
  close,
}: Props & { account: Account }) {
  const { target, textLimit, cwLimit, fileLimit, maxFiles } = composer;
  const ready = useReady();
  const storage = draftStorage(account, composer, edited);
  const [draft, setDraft] = useState(() =>
    edited ? draftOf(edited) : newDraft(target),
  );
  /** The post that is changed, as it is. */
  const [before, setBefore] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const running = useRef(false);
  const loaded = useRef(false);
  const textarea = useRef<HTMLTextAreaElement>(null);
  const inPlace = close !== undefined;

  const change = (changes: Partial<Draft>) =>
    setDraft((last) => ({ ...last, ...changes }));

  const cross = useCrossPost(
    account,
    draft,
    target === null && !edited && !draft.unknown && !draft.scheduled,
    () => {
      storage.remove(draft);
      setDraft(newDraft(target));
      setPicking(false);
    },
  );
  const editing = useEditAll(edited, editsAll);
  const changed = edited
    ? before !== "" && JSON.stringify(draft) !== before
    : !isEmpty(draft);
  // biome-ignore lint/correctness/useExhaustiveDependencies: once; the account and the target never change
  useEffect(() => {
    const stored = storage.load();
    if (edited) {
      // The server does not know the time zone.
      const now = { ...draft, schedule: scheduleOf(new Date(edited.at)) };
      setBefore(JSON.stringify(now));
      setDraft(stored ?? now);
    } else if (stored) setDraft(stored);
  }, []);
  useEffect(() => {
    if (ready && inPlace) textarea.current?.focus();
  }, [ready, inPlace]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only the draft changes
  useEffect(() => {
    // The first time, the draft that is stored has not been read yet.
    if (loaded.current) {
      if (edited && !changed) storage.remove(draft);
      else storage.save(draft);
    }
    loaded.current = true;
  }, [draft]);

  const {
    uploads,
    add,
    remove,
    busy: uploading,
  } = useUploads(account, fileLimit, (file: NoteFile, source) => {
    cross.keep(file, source);
    setDraft((last) => ({
      ...last,
      files: [
        ...last.files,
        { file, description: file.description, sensitive: file.sensitive },
      ],
    }));
  });
  useUnsent(uploading || changed);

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
          : await sendAs<NoteFile>(
              account,
              "PUT",
              `/files/${encodeURIComponent(file.id)}`,
              { description, sensitive },
            ),
      });
    }
    return files;
  }

  /** Asks mikao to do with the draft what its author wants. */
  async function ask(sending: Draft, at: Date | null) {
    if (edited && at && editing.active) {
      await editing.submit(sending, at);
      return () => scheduled(edited);
    }
    if (edited && at) {
      const { id, version } = edited;
      const plan = planOf(sending, target, at);
      const answer = await sendAs<ScheduledPost>(
        account,
        "PUT",
        `/scheduled/${id}`,
        { version, ...plan },
      );
      return () => scheduled(answer);
    }
    const { key } = sending;
    if (at) {
      const answer = await sendAs<ScheduledPost>(
        account,
        "POST",
        "/scheduled",
        {
          key,
          ...planOf(sending, target, at),
        },
      );
      return () => scheduled(answer);
    }
    const answer = await sendAs<Posted>(account, "POST", "/notes", {
      key,
      post: postOf(sending, target),
    });
    return () => posted(answer);
  }

  async function submit() {
    if (running.current) return;
    const time = draft.schedule && chosen(draft.schedule);
    if (time?.problem) {
      setError(time.problem);
      return;
    }
    running.current = true;
    setBusy(true);
    setError("");
    let sending = draft;
    /** Whether the note itself was asked for, and not only its files. */
    let asked = false;
    try {
      sending = { ...draft, files: await describeFiles() };
      if (cross.active) {
        asked = true;
        setDraft(sending);
        await cross.submit(sending, time?.at ?? null);
        return;
      }
      // Written down first: if the page goes now, the draft must not look
      // as if it had never been sent.
      // Changing a post twice does no harm.
      if (!edited) sending.sentAt ??= Date.now();
      storage.save(sending);
      setDraft(sending);
      asked = true;
      const done = await ask(sending, time?.at ?? null);
      storage.remove(sending);
      if (edited) {
        // It is as it was before for the question whether to leave.
        setBefore(JSON.stringify(sending));
      } else setDraft(newDraft(target));
      setPicking(false);
      done();
    } catch (caught) {
      const code = caught instanceof ApiError ? caught.code : "";
      if (asked && !edited) {
        setDraft({
          ...sending,
          scheduled: code === "already_scheduled",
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
                ? edited
                  ? "Nothing was changed."
                  : "Nothing was posted."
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

  const { visibility, cw, poll, localOnly, schedule, sentAt, unknown } = draft;
  const length = lengthOf(draft.text);
  const tooLong = textLimit > 0 && length > textLimit;
  const id = target?.note.id ?? "new";
  const label = edited ? "Scheduled post" : labelOf(target);
  const Audience = audienceIcons[visibility];
  const discard = () => {
    cross.forget();
    storage.remove(draft);
    setDraft(newDraft(target));
    setError("");
  };
  const again = () => {
    setDraft(asAnother(draft));
    setError("");
  };
  return (
    <form
      className="composer"
      method="post"
      aria-label={label}
      aria-busy={busy}
      onSubmit={(event) => {
        event.preventDefault();
        if (!unknown && !draft.scheduled) void submit();
      }}
    >
      <Acting account={account}>{label} as</Acting>
      <CrossPosted cross={cross} />
      <fieldset disabled={!ready || busy}>
        {target && <About target={target} />}
        {cw !== null && (
          <label className="field">
            <span>Content warning</span>
            <input
              type="text"
              value={cw}
              maxLength={cwLimit}
              autoComplete="off"
              required
              onChange={(event) => change({ cw: event.target.value })}
            />
          </label>
        )}
        <div className="field">
          <label className="visually-hidden" htmlFor={`text-${id}`}>
            Text
          </label>
          <textarea
            id={`text-${id}`}
            ref={textarea}
            className="composer-text"
            placeholder={target ? "What do you want to say?" : "What is new?"}
            value={draft.text}
            aria-invalid={tooLong}
            aria-describedby={`length-${id}`}
            onChange={(event) => change({ text: event.target.value })}
            onPaste={(event) => {
              const files = [...event.clipboardData.files];
              if (files.length === 0 || editing.active) return;
              event.preventDefault();
              attach(files);
            }}
          />
        </div>
        {poll && (
          <PollFields
            poll={poll}
            limits={composer}
            change={(poll) => change({ poll })}
          />
        )}
        <AttachmentList
          files={editing.active ? [] : draft.files}
          uploads={uploads}
          descriptionLimit={composer.descriptionLimit}
          change={(files) => change({ files })}
          remove={remove}
        />
        <div className="tools">
          <label className="tool" hidden={editing.active}>
            <Paperclip />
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
            className="tool"
            aria-expanded={picking}
            onClick={() => setPicking(!picking)}
          >
            <SmilePlus />
            Emoji
          </button>
          <Tool
            label="Content warning"
            icon={EyeOff}
            checked={cw !== null}
            change={(on) => change({ cw: on ? "" : null })}
          />
          <Tool
            label="Poll"
            icon={ChartColumn}
            checked={poll !== null}
            change={(on) =>
              change({
                poll: on
                  ? { choices: ["", ""], multiple: false, openFor: 0 }
                  : null,
              })
            }
          />
          {!edited && (
            <Tool
              label="Post it later"
              icon={CalendarClock}
              checked={schedule !== null}
              change={(on) => change({ schedule: on ? nextHour() : null })}
            />
          )}
          <small id={`length-${id}`} className={tooLong ? "too-long" : ""}>
            {length}
            {textLimit > 0 && ` of ${textLimit}`}
            <span className="visually-hidden"> characters</span>
          </small>
        </div>
        {picking && <EmojiPicker account={account} pick={insert} />}
        <label className="field">
          <span>Who can see it</span>
          <span className="with-icon">
            <Audience />
            <select
              value={visibility}
              onChange={(event) =>
                change({ visibility: event.target.value as Visibility })
              }
            >
              {(
                target?.visibilities ??
                (cross.active || editing.active
                  ? visibilities.filter(
                      (name) => name !== "specified" || name === visibility,
                    )
                  : visibilities)
              ).map((name) => (
                <option key={name} value={name}>
                  {audiences[name]}
                </option>
              ))}
            </select>
          </span>
        </label>
        {visibility === "specified" && (
          <Recipients
            account={account}
            target={target}
            chosen={draft.recipients}
            change={(recipients) => change({ recipients })}
          />
        )}
        {((!cross.active && !editing.active) || localOnly) && (
          <LocalOnly
            server={composer.localNotes}
            chosen={localOnly}
            forced={target?.localOnly === true}
            change={(localOnly) => change({ localOnly })}
          />
        )}
        {schedule && (
          <TimeField
            schedule={schedule}
            change={(schedule) => change({ schedule })}
          />
        )}
        <CrossPost cross={cross} draft={draft} discard={discard} />
        {editing.active && <EditAll editing={editing} draft={draft} />}
        {error && <Problem text={error} />}
        {unknown ? (
          <Unknown target={target} discard={discard} again={again} />
        ) : draft.scheduled ? (
          <AlreadyScheduled discard={discard} again={again} />
        ) : (
          <>
            {sentAt !== null && !busy && (
              <p>
                There was no answer when this was sent, so it may be posted or
                scheduled already. You can safely send it again: mikao posts
                this draft only once.
              </p>
            )}
            <div className="actions send">
              <button
                type="submit"
                className="main-button"
                disabled={
                  uploading ||
                  tooLong ||
                  isEmpty(draft) ||
                  (cross.active && cross.blocked)
                }
              >
                {edited ? <Save /> : schedule ? <CalendarClock /> : <Send />}
                {cross.active ? (
                  <span>{crossLabel(cross, schedule !== null)}</span>
                ) : (
                  <span>
                    {edited ? "Save" : schedule ? "Schedule" : "Post"} as{" "}
                    <Address address={account.address} />
                    {editing.active && " and the others"}
                  </span>
                )}
              </button>
              {close && (
                <button type="button" onClick={close}>
                  <X />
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
function About({ target: { note, quote, localOnly } }: { target: Target }) {
  const name = `@${acct(note.author.username, note.author.host)}`;
  return (
    <p className="with-sign">
      {quote ? <Quote /> : <Reply />}
      <span>
        {quote ? "Quotes a note by " : "Goes to "}
        <strong>{name}</strong>
        {!quote && note.channel && (
          <>
            , in the channel <bdi>{note.channel}</bdi>
            {localOnly
              ? ", where everybody can read it"
              : ", but this reply will not be in the channel"}
          </>
        )}
        .
      </span>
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

interface ToolProps extends Omit<SwitchProps, "disabled"> {
  icon: LucideIcon;
}

/** Adds a part to the draft, or removes it. */
function Tool({ label, icon: Icon, checked, change }: ToolProps) {
  return (
    <label className="tool">
      <input
        type="checkbox"
        checked={checked}
        onChange={(event) => change(event.target.checked)}
      />
      <Icon />
      {label}
    </label>
  );
}

interface LocalOnlyProps {
  server: LocalNotes;
  chosen: boolean;
  /** The other note stays on the server, so this one has to. */
  forced: boolean;
  change: (on: boolean) => void;
}

/**
 * Offers to keep the note on the server, where that exists. A draft that has
 * it chosen shows it everywhere: its author has to know, and decide.
 */
function LocalOnly({ server, chosen, forced, change }: LocalOnlyProps) {
  const on = chosen || forced;
  if (server === "leave" && !on) return null;
  return (
    <>
      <Switch
        label="Only on this server"
        checked={on}
        disabled={forced}
        change={change}
      />
      {server === "leave" && (
        <p className="problem">
          This server sends every note to other servers too.{" "}
          {forced
            ? "The other note is to stay here, so this one cannot be posted."
            : "To post this one, you have to allow that."}
        </p>
      )}
      {server === "unsure" && on && (
        <p>
          <small>
            mikao does not know yet whether this server keeps notes to itself.
            It asks before it sends this one, and sends nothing without a yes.
          </small>
        </p>
      )}
    </>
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
    const { id, username, host } = await sendAs<MisskeyUser>(
      account,
      "GET",
      `/recipients${query}`,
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
                  <X />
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
        <ActionButton action={add}>
          <UserRoundPlus />
          Add
        </ActionButton>
      </div>
    </div>
  );
}

interface AgainProps {
  discard: () => void;
  again: () => void;
}

/** The draft was scheduled before, and has perhaps been changed since. */
function AlreadyScheduled({ discard, again }: AgainProps) {
  const pages = useAccountPages();
  return (
    <div className="notice">
      <p>
        You can change it among{" "}
        <a href={pages.scheduled} target="_blank" rel="noreferrer">
          the scheduled posts
        </a>
        . What is written here is not saved there.
      </p>
      <div className="actions">
        <button type="button" onClick={discard}>
          Discard this draft
        </button>
        <button type="button" onClick={again}>
          Make it another note
        </button>
      </div>
    </div>
  );
}

interface UnknownProps extends AgainProps {
  target: Target | null;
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
