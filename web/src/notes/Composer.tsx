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
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { Acting } from "../Acting";
import { useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import {
  CrossPost,
  CrossPosted,
  CrossProblem,
  crossLabel,
} from "../crosspost/CrossPost";
import { EditAll, useEditAll } from "../crosspost/EditAll";
import { isStopped } from "../crosspost/signs";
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
import { Time } from "../Time";
import { useUnsent } from "../unsent";
import { useNow } from "../useNow";
import { useWords, type Vocabulary, wordsOf } from "../words";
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
  madeDirect,
  newDraft,
  planOf,
  postOf,
  recipientsOf,
  withRecipients,
} from "./draft";
import { EmojiPicker } from "./EmojiPicker";
import { lengthOf, withNames } from "./length";
import { Named } from "./Named";
import { withoutName } from "./names";
import { newPoll, PollFields } from "./PollFields";
import { reportUsed } from "./recent";
import { useAttachments } from "./useAttachments";
import { useSuggestions } from "./useSuggestions";
import { isOwn } from "./writes";

const visibilities: Visibility[] = ["public", "home", "followers", "specified"];

export interface ComposerState {
  /** The draft is being sent. */
  busy: boolean;
  /** Files are on their way, which stops when the composer goes. */
  uploading: boolean;
  /** Something is written that was not sent. */
  unsent: boolean;
  /** The browser has it as a draft, as it is now. */
  kept: boolean;
}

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
  /** Tells whoever may close the composer what would be lost. */
  report?: (state: ComposerState) => void;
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
  report,
}: Props & { account: Account }) {
  const { target, textLimit, cwLimit, maxFiles } = composer;
  const { can } = account;
  const words = wordsOf(account);
  const ready = useReady();
  const storage = draftStorage(account, composer, edited);
  const [draft, setDraft] = useState(() =>
    edited ? draftOf(edited, composer, account) : newDraft(composer, account),
  );
  /** The post that is changed, as it is. */
  const [before, setBefore] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const running = useRef(false);
  const loaded = useRef(false);
  const kept = useRef(true);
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
      setDraft(newDraft(composer, account));
      setPicking(false);
    },
  );
  const editing = useEditAll(account, edited, editsAll);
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
    const { current } = textarea;
    if (!ready || !inPlace || current === null) return;
    current.focus();
    // After the names of a reply.
    current.setSelectionRange(current.value.length, current.value.length);
  }, [ready, inPlace]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only the draft changes
  useEffect(() => {
    // The first time, the draft that is stored has not been read yet.
    if (loaded.current) {
      if (edited && !changed) storage.remove(draft);
      else kept.current = storage.save(draft);
    }
    loaded.current = true;
  }, [draft]);

  const attachments = useAttachments(
    account,
    draft,
    setDraft,
    (file) => limitOf(file, composer),
    cross.keep,
  );
  const uploading = attachments.busy;
  useUnsent(uploading || changed);
  useEffect(() =>
    report?.({
      busy,
      uploading,
      // What is on its way or unknown is with the draft, and found out later.
      unsent: changed || cross.active,
      kept: kept.current && cross.kept,
    }),
  );

  const latest = latestFor(draft.files);

  function attach(files: File[]) {
    const there = attachments.all.length;
    const room = (maxFiles || there + files.length) - there;
    attachments.add(files.slice(0, Math.max(room, 0)));
    setError(
      files.length > room
        ? `A ${words.note} can have ${maxFiles} files at most.`
        : "",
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

  async function describe(
    { id, name }: DraftFile["file"],
    said: Pick<DraftFile, "description" | "sensitive">,
  ): Promise<DraftFile["file"]> {
    const path = `/files/${encodeURIComponent(id)}`;
    const now = await sendAs<NoteFile>(account, "PUT", path, said);
    // Not every server knows the name. And what was said counts, not what
    // became of it, or it would be said again each time: once a post has the
    // file, some servers refuse that, and no lost answer could be asked for.
    return { ...now, name, ...said };
  }

  // Finding a user takes a while, in which others can be removed.
  const addRecipients = (users: Draft["recipients"]) =>
    setDraft((last) => withRecipients(last, users));

  const suggestions = useSuggestions({
    account,
    field: textarea,
    known: target
      ? [target.note.author, ...target.recipients].filter(
          (_, index) => index > 0 || !isOwn(target.note, account),
        )
      : [],
    // The same name is somebody else on another server.
    withHost: cross.active || editing.active,
    change: (text) => change({ text }),
  });

  /** The server has to know what was written about the files since. */
  async function describeFiles() {
    const files: DraftFile[] = [];
    for (const one of draft.files) {
      const { file, description, sensitive } = one;
      const same =
        file.description === description && file.sensitive === sensitive;
      files.push({
        ...one,
        file: same ? file : await describe(file, { description, sensitive }),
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
      const plan = planOf(sending, target, can, at);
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
          ...planOf(sending, target, can, at),
        },
      );
      return () => scheduled(answer);
    }
    const answer = await sendAs<Posted>(account, "POST", "/notes", {
      key,
      post: postOf(sending, target, can),
    });
    return () => posted(answer);
  }

  async function submit() {
    // A photo that was cropped must not go out as a whole.
    if (running.current || uploading || attachments.unfinished) return;
    const time = draft.schedule && chosen(draft.schedule);
    if (time?.problem) {
      setError(time.problem);
      return;
    }
    if (time?.at && time.at.getTime() > latest) {
      setError(
        "The server will have deleted the files by then. Choose an earlier time, or schedule this later with new files.",
      );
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
      } else setDraft(newDraft(composer, account));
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
                : `This may have been posted when you sent it before: look at your ${words.note}s first.`
            } Your text is still on this page, but no longer kept as a draft: copy it if you need it, then log in again.`
          : asked
            ? caught.message
            : `The ${words.note} was not sent${draft.sentAt === null ? "" : " again"}, as the descriptions of its files could not be saved. ${caught.message}`,
      );
    } finally {
      running.current = false;
      setBusy(false);
    }
  }

  const { visibility, cw, poll, localOnly, schedule, sentAt, unknown } = draft;
  const recipients = recipientsOf(draft, target, can);
  const length = lengthOf(
    can.namesRecipients ? withNames(draft.text, recipients) : draft.text,
    cw,
    composer,
  );
  const tooLong = textLimit > 0 && length > textLimit;
  // Several composers can be in one document.
  const id = useId();
  const label = edited ? "Scheduled post" : labelOf(target, words);
  const Audience = audienceIcons[visibility];
  const discard = () => {
    cross.forget();
    storage.remove(draft);
    setDraft(newDraft(composer, account));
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
        {target && <About target={target} names={can.namesRecipients} />}
        {cw !== null && (
          <label className="field">
            <span>Content warning</span>
            <input
              type="text"
              value={cw}
              maxLength={cwLimit || undefined}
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
            {...suggestions.field}
            onChange={(event) => change({ text: event.target.value })}
            onPaste={(event) => {
              const files = [...event.clipboardData.files];
              if (files.length === 0 || editing.active) return;
              event.preventDefault();
              attach(files);
            }}
          />
          {suggestions.list}
        </div>
        {poll && (
          <PollFields
            poll={poll}
            limits={composer}
            change={(poll) => change({ poll })}
          />
        )}
        {!editing.active && (
          <AttachmentList
            attachments={attachments}
            descriptionLimit={composer.descriptionLimit}
            marksEach={!can.sensitiveNotes}
            sensitive={draft.sensitive}
            keeps={can.keepsFiles}
          />
        )}
        {can.sensitiveNotes && draft.files.length > 0 && (
          <Switch
            label="The files are sensitive"
            checked={draft.sensitive}
            change={(sensitive) => change({ sensitive })}
          />
        )}
        <DeletedFiles files={draft.files} />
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
            aria-haspopup="dialog"
            aria-expanded={picking}
            onClick={() => setPicking(true)}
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
                poll: on ? newPoll(composer) : null,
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
        {picking && (
          <EmojiPicker
            account={account}
            title="Emoji for the text"
            pick={(emoji) => {
              insert(emoji);
              reportUsed(account, emoji);
            }}
            close={() => setPicking(false)}
            next={textarea}
          />
        )}
        <label className="field">
          <span>Who can see it</span>
          <span className="with-icon">
            <Audience />
            <select
              value={visibility}
              onChange={(event) => {
                const next = event.target.value as Visibility;
                change(
                  next === "specified"
                    ? madeDirect(draft, target, account)
                    : { visibility: next },
                );
              }}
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
                  {words.audiences[name]}
                </option>
              ))}
            </select>
          </span>
        </label>
        {can.namesRecipients &&
          target?.quote &&
          visibility !== "specified" &&
          !isOwn(target.note, account) && (
            <p className="muted">
              The author of the {words.note} that you quote is told of yours,
              and can read it in any case.
            </p>
          )}
        {(visibility === "specified" || recipients.length > 0) && (
          <Recipients
            account={account}
            target={target}
            direct={visibility === "specified"}
            chosen={draft.recipients}
            add={addRecipients}
            remove={(user) =>
              change({
                recipients: draft.recipients.filter(({ id }) => id !== user.id),
                text: withoutName(draft.text, user, account),
              })
            }
          />
        )}
        <Named
          account={account}
          target={target}
          draft={draft}
          add={addRecipients}
        />
        {((!cross.active && !editing.active) || localOnly) && (
          <LocalOnly
            server={composer.localNotes}
            chosen={localOnly}
            forced={target?.localOnly === true}
            change={(localOnly) => change({ localOnly })}
          />
        )}
        {draft.language && (
          <p className="muted">
            Its language is given as <Language code={draft.language} />
            {/* They can have changed since the draft was begun. */}
            {draft.language === composer.language &&
              ", as the settings of the account on its server say"}
            .
          </p>
        )}
        {schedule && (
          <TimeField
            schedule={schedule}
            change={(schedule) => change({ schedule })}
          />
        )}
        {schedule && latest < Number.POSITIVE_INFINITY && (
          <p className="muted">
            The server deletes the files if nothing is posted with them within a
            day. The latest possible time is <Time value={latest} exact />.
          </p>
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
                  attachments.unfinished ||
                  tooLong ||
                  isEmpty(draft) ||
                  (cross.active && (cross.blocked || isStopped(cross, draft)))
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
            <CrossProblem cross={cross} draft={draft} />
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

export const labelOf = (target: Target | null, { note }: Vocabulary) =>
  target === null ? `New ${note}` : target.quote ? "Quote" : "Reply";

/** How many bytes a file may have, by what the browser takes it for. */
const limitOf = ({ type }: File, { fileLimit, imageLimit }: ComposerData) =>
  // A picture that moves can count as a video.
  imageLimit > 0 && type.startsWith("image/") && type !== "image/gif"
    ? imageLimit
    : fileLimit;

/** mikao may send a scheduled post so much later than planned. */
const hour = 60 * 60 * 1000;

/** The latest time at which a post with the files can be planned. */
const latestFor = (files: DraftFile[]) =>
  Math.min(
    ...files.map(({ file: { keptUntil } }) =>
      keptUntil ? Date.parse(keptUntil) - hour : Number.POSITIVE_INFINITY,
    ),
  );

/** Names files of an old draft that the server has not kept. */
function DeletedFiles({ files }: { files: DraftFile[] }) {
  const now = useNow();
  const gone = files.filter(
    ({ file: { keptUntil } }) =>
      keptUntil && now !== null && Date.parse(keptUntil) < now,
  );
  if (gone.length === 0) return null;
  return (
    <p className="problem">
      The server keeps a file for a day if nothing is posted with it, so it has
      deleted {gone.map(({ file }) => file.name).join(", ")} by now. Remove and
      attach again what you still need.
    </p>
  );
}

/** The name of a language in English, as all of mikao is. */
function Language({ code }: { code: string }) {
  const ready = useReady();
  let name = code;
  try {
    // The server and the browser can know different names.
    if (ready) {
      name = new Intl.DisplayNames("en", { type: "language" }).of(code) ?? code;
    }
  } catch {
    // It is no code that the browser takes for one.
  }
  return <bdi>{name}</bdi>;
}

/**
 * Says to whom a reply goes, as an author's name may be anybody's. With names,
 * it goes only to those who are named, and the author may not be among them.
 */
function About({
  target: { note, quote, localOnly },
  names,
}: {
  target: Target;
  names: boolean;
}) {
  const words = useWords();
  const name = `@${acct(note.author.username, note.author.host)}`;
  return (
    <p className="with-sign">
      {quote ? <Quote /> : <Reply />}
      <span>
        {quote
          ? `Quotes a ${words.note} by `
          : names
            ? `Replies to a ${words.note} by `
            : "Goes to "}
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
        {quote && note.quotable === "asks" && (
          <> Others see what you quote only once its author has agreed.</>
        )}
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
  const { note } = useWords();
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
          This server sends every {note} to other servers too.{" "}
          {forced
            ? "The other one is to stay here, so this one cannot be posted."
            : "To post this one, you have to allow that."}
        </p>
      )}
      {server === "unsure" && on && (
        <p>
          <small>
            mikao does not know yet whether this server keeps {note}s to itself.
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
  direct: boolean;
  chosen: Draft["recipients"];
  add: (users: Draft["recipients"]) => void;
  /** Takes the name out of the text, too. */
  remove: (user: Draft["recipients"][0]) => void;
}

/** Those who get a direct note, or whom mikao names in a reply. */
function Recipients({
  account,
  target,
  direct,
  chosen,
  add: addThem,
  remove,
}: RecipientsProps) {
  const { note } = useWords();
  const names = account.can.namesRecipients;
  const [name, setName] = useState("");
  /** Misskey adds the one who is replied to in any case. */
  const isFixed = (id: string) =>
    !names && target !== null && !target.quote && target.note.author.id === id;

  async function add() {
    if (name.trim() === "") return;
    const query = `?name=${encodeURIComponent(name)}`;
    const { id, username, host } = await sendAs<MisskeyUser>(
      account,
      "GET",
      `/recipients${query}`,
    );
    addThem([{ id, username, host }]);
    setName("");
  }

  return (
    <div>
      <p>{whoGetsIt(names, direct, chosen.length === 0)}</p>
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
                  onClick={() => remove({ id, username, host })}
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
          {names
            ? `${target.omitted} more whom the other ${note} names are left out.`
            : `${target.omitted} more who got the other note will not get this one.`}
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

function whoGetsIt(names: boolean, direct: boolean, none: boolean) {
  if (direct) {
    if (none) return "Nobody but you will see it.";
    return names
      ? "It goes to these users and to nobody else. mikao writes the names that the text lacks in front of it:"
      : "It goes to these users:";
  }
  return "These users are told of it. mikao writes their names in front of the text:";
}

interface AgainProps {
  discard: () => void;
  again: () => void;
}

/** The draft was scheduled before, and has perhaps been changed since. */
function AlreadyScheduled({ discard, again }: AgainProps) {
  const pages = useAccountPages();
  const { note } = useWords();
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
          Make it another {note}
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
  const { note } = useWords();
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
        {look(pages.home, "your home timeline")} has your newest {note}s
        {target && !target.quote && (
          <>
            , and {look(pages.note(target.note.id), `the ${note}`)} its replies
          </>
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
