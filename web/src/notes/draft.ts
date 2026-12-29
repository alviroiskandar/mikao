import { accountStorage } from "../accounts";
import type {
  Account,
  Composer,
  MisskeyUser,
  NoteFile,
  Post,
  ScheduledPost,
  Target,
  Visibility,
} from "../pagedata.gen";
import type { Schedule } from "../scheduled/time";

/** What is written in a composer and was not posted yet. */
export interface Draft {
  /**
   * Names the note that this becomes. mikao posts only one with it, so it
   * must stay the same as long as nobody knows whether that has happened.
   */
  key: string;
  /**
   * When mikao was asked to post it, if no clear answer came: in
   * milliseconds since 1970, or null.
   */
  sentAt: number | null;
  /** The answer was that nobody knows whether it was posted. */
  unknown: boolean;
  /** The answer was that it is scheduled already, perhaps differently. */
  scheduled: boolean;
  text: string;
  /** The content warning, or null without one. */
  cw: string | null;
  visibility: Visibility;
  recipients: Recipient[];
  localOnly: boolean;
  files: DraftFile[];
  poll: DraftPoll | null;
  /** When to post it, or null for at once. */
  schedule: Schedule | null;
}

export type Recipient = Pick<MisskeyUser, "id" | "username" | "host">;

/** A file that was uploaded, with what is written about it since. */
export interface DraftFile {
  /** As the server has it. */
  file: Pick<NoteFile, "id" | "name" | "description" | "sensitive">;
  description: string;
  sensitive: boolean;
}

export interface DraftPoll {
  choices: string[];
  multiple: boolean;
  /** In seconds, or 0 for no end. */
  openFor: number;
}

/** mikao forgets a key after a week. A bit less, as clocks differ. */
const keyLifetime = 6 * 24 * 60 * 60 * 1000;

const newKey = () => crypto.randomUUID();

export function newDraft(target: Target | null): Draft {
  return {
    key: newKey(),
    sentAt: null,
    unknown: false,
    scheduled: false,
    text: "",
    cw: null,
    // The first is the widest that the other note allows.
    visibility: target?.visibilities[0] ?? "public",
    recipients: (target?.recipients ?? []).map(({ id, username, host }) => ({
      id,
      username,
      host,
    })),
    localOnly: target?.localOnly ?? false,
    files: [],
    poll: null,
    schedule: null,
  };
}

/** Makes a draft for changing a scheduled post, but without its time. */
export function draftOf({
  id,
  version,
  post,
  files,
  recipients,
}: ScheduledPost): Draft {
  return {
    ...newDraft(null),
    // One of an older version must not replace what is there now.
    key: `${id}:${version}`,
    ...(post && {
      text: post.text,
      cw: post.cw || null,
      visibility: post.visibility,
      localOnly: post.localOnly,
      poll: post.poll,
    }),
    recipients,
    files: files.map((file) => ({
      file,
      description: file.description,
      sensitive: file.sensitive,
    })),
  };
}

/** Makes a note of its own of a draft that may have been posted. */
export const asAnother = (draft: Draft): Draft => ({
  ...draft,
  key: newKey(),
  sentAt: null,
  unknown: false,
  scheduled: false,
});

/** Whether there is nothing in it that somebody would miss. */
export const isEmpty = ({ text, cw, files, poll }: Draft) =>
  text.trim() === "" &&
  !cw?.trim() &&
  files.length === 0 &&
  !poll?.choices.some((choice) => choice.trim() !== "");

const nameOf = (target: Target | null) =>
  target === null
    ? "draft"
    : `draft:${target.quote ? "quote" : "reply"}:${target.note.id}`;

/**
 * The drafts of an account in this browser, one for each occasion. Those
 * for changing a scheduled post have it as edited.
 */
export function draftStorage(
  account: Pick<Account, "id">,
  { target }: Composer,
  edited?: ScheduledPost,
) {
  const storage = accountStorage(account);
  const name = edited ? `draft:scheduled:${edited.id}` : nameOf(target);
  const load = (): Draft | null => {
    const stored = storage.get(name);
    if (stored === null) return null;
    let draft: Draft;
    try {
      // Another version of mikao may have written it.
      draft = { ...newDraft(target), ...JSON.parse(stored) };
    } catch {
      return null;
    }
    if (edited && draft.key !== draftOf(edited).key) return null;
    const allowed = target?.visibilities;
    if (allowed?.[0] && !allowed.includes(draft.visibility)) {
      draft.visibility = allowed[0];
    }
    const { sentAt } = draft;
    if (sentAt !== null && Date.now() - sentAt > keyLifetime) {
      draft.unknown = true;
    }
    return draft;
  };
  return {
    load,
    /** Returns false if the browser does not keep it. */
    save(draft: Draft): boolean {
      if (!isEmpty(draft)) return storage.set(name, JSON.stringify(draft));
      this.remove(draft);
      return true;
    },
    /** Leaves the draft of another tab. */
    remove(draft: Draft) {
      if (load()?.key === draft.key) storage.remove(name);
    },
  };
}

/** What mikao is asked to post. */
export function postOf(draft: Draft, target: Target | null): Post {
  const { cw, poll, visibility } = draft;
  const id = target?.note.id ?? "";
  return {
    text: draft.text,
    cw: cw ?? "",
    visibility,
    recipientIds:
      visibility === "specified" ? draft.recipients.map(({ id }) => id) : [],
    localOnly: draft.localOnly || target?.localOnly === true,
    replyId: target?.quote ? "" : id,
    quoteId: target?.quote ? id : "",
    fileIds: draft.files.map(({ file }) => file.id),
    poll: poll && {
      ...poll,
      choices: poll.choices.filter((choice) => choice.trim() !== ""),
    },
  };
}

/** What mikao is asked to post later, or to change a scheduled post to. */
export const planOf = (draft: Draft, target: Target | null, at: Date) => ({
  at: at.toISOString(),
  post: postOf(draft, target),
  // Their names are for whoever looks at it or changes it.
  files: draft.files.map(({ file: { id, name }, description, sensitive }) => ({
    id,
    name,
    description,
    sensitive,
  })),
  recipients: draft.visibility === "specified" ? draft.recipients : [],
});

/** Counts characters as Misskey does, for which an emoji can be several. */
export const lengthOf = (text: string) => Array.from(text).length;
