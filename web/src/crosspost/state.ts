import { accountStorage } from "../accounts";
import type { Draft } from "../notes/draft";
import type {
  Account,
  Composer,
  CrossOutcome,
  CrossPostResult,
  NoteFile,
  Post,
  ScheduledFile,
} from "../pagedata.gen";

/** What is chosen for one of the accounts that post a draft together. */
export interface Target {
  /** The id of the connection. */
  id: string;
  /** A text for this account alone, or null for that of the draft. */
  text: string | null;
  /**
   * Null for the key of the draft: mikao tells the keys of accounts apart, so
   * all can have the same. It takes another one once the author has said that
   * an unknown note was not posted.
   */
  key: string | null;
  /** Files in its drive, by the ids that they have in the draft. */
  files: Record<string, Stored>;
  /**
   * What became of it, or null if it was not asked. "asked" means that no
   * answer came so far.
   */
  outcome: CrossOutcome | "asked" | null;
  noteId: string;
  /** Why, or what its author has to know. */
  message: string;
}

/** A file that was uploaded, as its server describes it. */
export type Stored = Pick<
  NoteFile,
  "id" | "name" | "description" | "sensitive" | "keptUntil"
>;

/** The accounts that post a draft, that of the page first. */
export interface CrossDraft {
  /** The draft that this is about. */
  key: string;
  targets: Target[];
  /** The sizes of the files that were chosen, by their ids in the draft. */
  sizes: Record<string, number>;
}

export const newTarget = (id: string): Target => ({
  id,
  text: null,
  key: null,
  files: {},
  outcome: null,
  noteId: "",
  message: "",
});

export const alone = (account: Pick<Account, "id">, key: string) => ({
  key,
  targets: [newTarget(account.id)],
  sizes: {},
});

/** Whether it was posted, or scheduled, and nothing is left to do. */
export const isDone = ({ outcome }: Target) =>
  outcome === "posted" || outcome === "scheduled";

/** Whether nobody knows if it was posted. Asking again could post it twice. */
export const isUnknown = ({ outcome }: Target) => outcome === "unknown";

/** Whether the outcome will be known by itself. */
export const isOnItsWay = ({ outcome }: Target) =>
  outcome === "sending" || outcome === "asked";

/** Whether it surely was not posted, so that it can be sent. */
export const canBeSent = (target: Target) =>
  !isDone(target) && !isUnknown(target) && !isOnItsWay(target);

/** Whether anything was asked for. The account of the page is one of several since. */
export const hasBegun = ({ targets }: CrossDraft) =>
  targets.some(({ outcome }) => outcome !== null);

const storageName = "crosspost";

/** Keeps the choice beside the draft of the account whose page it is. */
export function crossStorage(account: Pick<Account, "id">) {
  const storage = accountStorage(account);
  return {
    load(key: string): CrossDraft | null {
      try {
        const stored = JSON.parse(storage.get(storageName) ?? "null");
        if (stored?.key !== key) return null;
        return {
          ...stored,
          // Another version of mikao may have written it.
          targets: stored.targets.map((target: Target) => ({
            ...newTarget(target.id),
            ...target,
          })),
        };
      } catch {
        return null;
      }
    },
    /** Returns whether the browser keeps it. */
    save(cross: CrossDraft): boolean {
      return storage.set(storageName, JSON.stringify(cross));
    },
    /** Leaves that of another draft. */
    remove(key: string) {
      if (this.load(key) !== null) storage.remove(storageName);
    },
  };
}

/** Why an account cannot post, or nothing. */
export function whyNot(account: Account): string {
  if (account.state === "disabled") return "It is disabled.";
  if (account.state === "invalid") return "It needs a new access token.";
  if (!account.can.write) return "mikao cannot post with it yet.";
  if (account.lacks.includes("write:notes")) {
    return "It needs another approval on its server.";
  }
  return "";
}

/**
 * Whether a file is to be sensitive. The server of the page's account may mark
 * whole notes, and that of another one files.
 */
export const isSensitive = (draft: Draft, sensitive: boolean, page: Account) =>
  sensitive || (page.can.sensitiveNotes && draft.sensitive);

/** What mikao is asked to post with one of the accounts. */
export const targetOf = (
  target: Target,
  draft: Draft,
  page: Account,
  /** What the account has set, unless it is that of the page. */
  set?: Pick<Composer, "sensitive">,
) => ({
  connection: target.id,
  key: target.key ?? draft.key,
  text: target.text,
  files: draft.files.map(({ file, description, sensitive }): ScheduledFile => {
    const { id, name, keptUntil } = target.files[file.id] ?? file;
    return {
      id,
      name,
      description,
      sensitive: isSensitive(draft, sensitive, page) || set?.sensitive === true,
      ...(keptUntil && { keptUntil }),
    };
  }),
});

/** What all accounts have in common. The files belong to each. */
export const commonOf = (post: Post): Post => ({ ...post, fileIds: [] });

/** Writes down what mikao has answered about some of the accounts. */
export const withResults = (
  cross: CrossDraft,
  results: CrossPostResult[],
): CrossDraft => ({
  ...cross,
  targets: cross.targets.map((target) => {
    const result = results.find(({ connection }) => connection === target.id);
    if (!result) return target;
    const { outcome, noteId, warning, problem, scheduled } = result;
    return {
      ...target,
      outcome,
      noteId: noteId || (scheduled?.id ?? ""),
      message: problem?.message ?? warning,
    };
  }),
});

/** Chooses other accounts. What was sent already stays, with its outcome. */
export function choose(cross: CrossDraft, ids: string[]): CrossDraft {
  const [first, ...others] = cross.targets;
  if (!first) return cross;
  const kept = others.filter(
    (target) =>
      ids.includes(target.id) ||
      (target.outcome !== null && !canBeSent(target)),
  );
  const added = ids.filter(
    (id) => id !== first.id && !others.some((target) => target.id === id),
  );
  return { ...cross, targets: [first, ...kept, ...added.map(newTarget)] };
}
