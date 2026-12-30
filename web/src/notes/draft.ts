import { accountStorage } from "../accounts";
import type {
  Abilities,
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
import { withNames } from "./length";
import { isNamed, namesFor, withoutOthers, written } from "./names";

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
  /**
   * The names that mikao has written in front of the text of a reply. A draft
   * without this is of a version that wrote them when it posted a reply.
   */
  names?: string;
  /** The content warning, or null without one. */
  cw: string | null;
  visibility: Visibility;
  recipients: Recipient[];
  localOnly: boolean;
  /** About all files, where the server has no mark for each. */
  sensitive: boolean;
  /** Of the text, or empty where notes have none. */
  language: string;
  files: DraftFile[];
  poll: DraftPoll | null;
  /** When to post it, or null for at once. */
  schedule: Schedule | null;
}

export type Recipient = Pick<MisskeyUser, "id" | "username" | "host">;

/** A file that was uploaded, with what is written about it since. */
export interface DraftFile {
  /**
   * Names the attachment in this browser, and stays when a cropped photo takes
   * the place of the whole one. Drafts of older versions lack it; keyOfFile.
   */
  key?: string;
  /** As the server has it. Not all drafts know where it can be seen. */
  file: Pick<
    NoteFile,
    "id" | "name" | "description" | "sensitive" | "keptUntil"
  > &
    Partial<Pick<NoteFile, "type" | "url" | "thumbnailUrl">>;
  description: string;
  sensitive: boolean;
  /** The file is a part of the photo that the author has. */
  cropped?: boolean;
  /**
   * The author has cropped the photo, and the file is still the one before that.
   * Nothing may be posted with it until the other one has arrived, or the author
   * has said that this one stays.
   */
  cropping?: boolean;
}

export const keyOfFile = ({ key, file }: DraftFile) => key ?? file.id;

export interface DraftPoll {
  choices: string[];
  multiple: boolean;
  /** In seconds, or 0 for no end. */
  openFor: number;
}

/** mikao forgets a key after a week. A bit less, as clocks differ. */
const keyLifetime = 6 * 24 * 60 * 60 * 1000;

const newKey = () => crypto.randomUUID();

export function newDraft(
  { target, visibility, sensitive, language }: Composer,
  account: Account,
): Draft {
  const names = written(namesFor(target, account).names);
  return {
    key: newKey(),
    sentAt: null,
    unknown: false,
    scheduled: false,
    text: names,
    names,
    cw: null,
    visibility,
    recipients: recipientsAtFirst(target),
    localOnly: target?.localOnly ?? false,
    sensitive,
    language,
    files: [],
    poll: null,
    schedule: null,
  };
}

const recipientsAtFirst = (target: Target | null): Recipient[] =>
  (target?.recipients ?? []).map(({ id, username, host }) => ({
    id,
    username,
    host,
  }));

/**
 * Brings a draft that has no names yet to have them in its text, as mikao
 * would have written them. One that was sent stays as it was: its key stands for
 * that, and what became of it may be unknown.
 */
function withNamesInText(
  draft: Draft,
  target: Target | null,
  can: Abilities,
): Draft {
  const { names: _, ...old } = draft;
  if (draft.sentAt !== null || draft.unknown || draft.scheduled) return old;
  const names = "";
  if (
    !can.namesRecipients ||
    target === null ||
    target.quote ||
    draft.visibility === "specified"
  ) {
    return { ...old, names };
  }
  return {
    ...old,
    names,
    text: withNames(draft.text, draft.recipients),
    recipients: recipientsAtFirst(target),
  };
}

// One of an older version must not replace what is there now.
const keyOf = ({ id, version }: ScheduledPost) => `${id}:${version}`;

/** Makes a draft for changing a scheduled post, but without its time. */
export function draftOf(
  edited: ScheduledPost,
  composer: Composer,
  account: Account,
): Draft {
  const { post, files, recipients } = edited;
  const draft = {
    ...newDraft(composer, account),
    key: keyOf(edited),
    ...(post && {
      text: post.text,
      cw: post.cw || null,
      visibility: post.visibility,
      localOnly: post.localOnly,
      sensitive: post.sensitive ?? false,
      language: post.language || composer.language,
      poll: post.poll,
    }),
    recipients,
    files: files.map((file) => ({
      file,
      description: file.description,
      sensitive: file.sensitive,
    })),
  };
  return withNamesInText(draft, composer.target, account.can);
}

/** Makes a note of its own of a draft that may have been posted. */
export const asAnother = (draft: Draft): Draft => ({
  ...draft,
  key: newKey(),
  sentAt: null,
  unknown: false,
  scheduled: false,
});

/** The words of a text. */
const wordsIn = (text: string) => text.split(/\s+/).filter(Boolean);

/** Whether there is nothing in it but names that mikao has written. */
function isWithoutText({ text, names = "" }: Draft) {
  const own = wordsIn(names);
  return wordsIn(text).every((word) => own.includes(word));
}

/** Whether there is nothing in it that somebody would miss. */
export const isEmpty = (draft: Draft) => {
  const { cw, files, poll } = draft;
  return (
    isWithoutText(draft) &&
    !cw?.trim() &&
    files.length === 0 &&
    !poll?.choices.some((choice) => choice.trim() !== "")
  );
};

const nameOf = (target: Target | null) =>
  target === null
    ? "draft"
    : `draft:${target.quote ? "quote" : "reply"}:${target.note.id}`;

/**
 * The drafts of an account in this browser, one for each occasion. Those
 * for changing a scheduled post have it as edited.
 */
export function draftStorage(
  account: Account,
  composer: Composer,
  edited?: ScheduledPost,
) {
  const { target } = composer;
  const storage = accountStorage(account);
  const name = edited ? `draft:scheduled:${edited.id}` : nameOf(target);
  const load = (): Draft | null => {
    const stored = storage.get(name);
    if (stored === null) return null;
    let draft: Draft;
    try {
      // Another version of mikao may have written it.
      const parsed = JSON.parse(stored);
      draft = { ...newDraft(composer, account), ...parsed };
      if (parsed.names === undefined) {
        draft = withNamesInText(draft, target, account.can);
      }
    } catch {
      return null;
    }
    if (edited && draft.key !== keyOf(edited)) return null;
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

/**
 * Those whom a direct note is for. Of any other one, the text alone says whom it
 * names, but for drafts that were sent before it was so.
 */
export const recipientsOf = (
  { visibility, recipients, names }: Draft,
  target: Target | null,
  { namesRecipients }: Abilities,
) =>
  visibility === "specified" ||
  (names === undefined && namesRecipients && target !== null && !target.quote)
    ? recipients
    : [];

/**
 * Makes a note that others were told of a direct one. Of those who take part,
 * it goes only to whom the text still names, and to those whom the server
 * includes in any case.
 */
export function madeDirect(
  draft: Draft,
  target: Target | null,
  account: Account,
): Partial<Draft> {
  const visibility = "specified";
  if (target === null || target.quote || draft.names === undefined) {
    return { visibility };
  }
  const recipients = recipientsAtFirst(target).filter(
    (user) =>
      isNamed(user, draft.text, account) ||
      (!account.can.namesRecipients && user.id === target.note.author.id),
  );
  // Other names that mikao has written would reach users who are not chosen.
  const text = withoutOthers(draft.text, draft.names, recipients, account);
  return { visibility, recipients, text };
}

/** Adds users to the recipients of a draft, as it is by now. */
export const withRecipients = (draft: Draft, users: Recipient[]): Draft => ({
  ...draft,
  recipients: [
    ...draft.recipients,
    ...users.filter(
      ({ id }) => !draft.recipients.some((user) => user.id === id),
    ),
  ],
});

/** What mikao is asked to post. */
export function postOf(
  draft: Draft,
  target: Target | null,
  can: Abilities,
): Post {
  const { cw, poll, visibility, sensitive, language, files } = draft;
  const id = target?.note.id ?? "";
  return {
    text: draft.text,
    cw: cw ?? "",
    visibility,
    recipientIds: recipientsOf(draft, target, can).map(({ id }) => id),
    localOnly: draft.localOnly || target?.localOnly === true,
    replyId: target?.quote ? "" : id,
    quoteId: target?.quote ? id : "",
    fileIds: draft.files.map(({ file }) => file.id),
    poll: poll && {
      ...poll,
      choices: poll.choices.filter((choice) => choice.trim() !== ""),
    },
    ...(can.sensitiveNotes && files.length > 0 && { sensitive }),
    ...(language && { language }),
  };
}

/** What mikao is asked to post later, or to change a scheduled post to. */
export const planOf = (
  draft: Draft,
  target: Target | null,
  can: Abilities,
  at: Date,
) => ({
  at: at.toISOString(),
  post: postOf(draft, target, can),
  // Their names are for whoever looks at it or changes it.
  files: draft.files.map(
    ({ file: { id, name, keptUntil }, description, sensitive }) => ({
      id,
      name,
      description,
      sensitive,
      ...(keptUntil && { keptUntil }),
    }),
  ),
  recipients: recipientsOf(draft, target, can),
});
