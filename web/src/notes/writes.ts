import { useAccounts } from "../accounts";
import { ApiError, sendAs } from "../api";
import type {
  Account,
  ChangedNote,
  Note,
  Posted,
  Reaction,
} from "../pagedata.gen";
import { useReportNote } from "./changes";
import { plainEmoji } from "./choices";

/** Whether an account has written a note. Names are not case-sensitive. */
export const isOwn = ({ author }: Note, { address }: Account) =>
  author.host === "" &&
  address.toLowerCase().startsWith(`${author.username.toLowerCase()}@`);

export const mineOf = ({ reactions }: Note) =>
  reactions.find(({ mine }) => mine);

/** Returns the note as it is once the account has this reaction, or none. */
export function withReaction(
  note: Note,
  mine: Pick<Reaction, "reaction" | "url"> | null,
): Note {
  const others = note.reactions
    .map((reaction) =>
      reaction.mine
        ? { ...reaction, count: reaction.count - 1, mine: false }
        : reaction,
    )
    .filter(({ count }) => count > 0);
  if (mine === null) return { ...note, reactions: others };
  const same = others.find(({ reaction }) => reaction === mine.reaction);
  return {
    ...note,
    reactions: same
      ? others.map((reaction) =>
          reaction === same
            ? { ...same, count: same.count + 1, mine: true }
            : reaction,
        )
      : [...others, { ...mine, count: 1, mine: true, usable: true }],
  };
}

function withVote(note: Note, choice: number): Note {
  if (note.poll === null) return note;
  const choices = note.poll.choices.map((given, index) =>
    index === choice ? { ...given, votes: given.votes + 1, mine: true } : given,
  );
  return { ...note, poll: { ...note.poll, choices } };
}

const lost =
  "There was no answer: the note may have been renoted or not. You can safely try again here. Once you have left or reloaded this page, look at your notes first.";

/** What to say if it is not known whether a note was renoted. */
const unclearRenote: Record<string, string> = {
  outcome_unknown:
    "The server gave no clear answer: the note may have been renoted or not. Look at your notes before you try again, for which you have to load this page again.",
  still_sending: lost,
  unreachable: lost,
  unknown: lost,
};

/**
 * What the account of the page can do with a note, or null if there is none or
 * mikao only reads with it. The
 * page shows a reaction at once, and takes it back if it fails: then the
 * function throws an ApiError.
 */
export function useNoteWrites(note: Note) {
  const { current } = useAccounts();
  const report = useReportNote();
  if (!current?.can.write) return null;
  const path = `/notes/${encodeURIComponent(note.id)}`;

  async function change(expected: Note, ask: () => Promise<ChangedNote>) {
    report(note.id, expected);
    try {
      const { note: now } = await ask();
      if (now !== null) report(note.id, now);
      return now ?? expected;
    } catch (error) {
      report(note.id, note);
      throw error;
    }
  }

  return {
    account: current,
    react: (reaction: string, url: string) =>
      change(
        withReaction(note, {
          reaction: plainEmoji(reaction).replace(/:$/, "@.:"),
          url,
        }),
        () => sendAs(current, "PUT", `${path}/reaction`, { reaction }),
      ),
    unreact: () =>
      change(withReaction(note, null), () =>
        sendAs(current, "DELETE", `${path}/reaction`),
      ),
    /** Shows only when it is done, as it cannot be taken back. */
    async vote(choice: number) {
      const { note: now } = await sendAs<ChangedNote>(
        current,
        "POST",
        `${path}/votes`,
        {
          choice,
        },
      );
      report(note.id, now ?? withVote(note, choice));
    },
    /** key must stay the same until it is known whether it was renoted. */
    async renote(key: string) {
      let posted: Posted;
      try {
        posted = await sendAs<Posted>(current, "POST", `${path}/renotes`, {
          key,
        });
      } catch (error) {
        if (error instanceof ApiError && error.code in unclearRenote) {
          throw new ApiError(error.code, unclearRenote[error.code] ?? "");
        }
        throw error;
      }
      report(note.id, { ...note, renotesCount: note.renotesCount + 1 });
      return posted;
    },
    /** Takes back a renote of the note, by the id of the renote. */
    async takeBack(renoteId: string) {
      const renote = `/renotes/${encodeURIComponent(renoteId)}`;
      await sendAs(current, "DELETE", renote);
      report(note.id, {
        ...note,
        renotesCount: Math.max(note.renotesCount - 1, 0),
      });
      report(renoteId, null);
    },
    remove: () => sendAs(current, "DELETE", path),
    reportRemoved: () => report(note.id, null),
    reportReply: () =>
      report(note.id, { ...note, repliesCount: note.repliesCount + 1 }),
  };
}

export type NoteWrites = NonNullable<ReturnType<typeof useNoteWrites>>;
