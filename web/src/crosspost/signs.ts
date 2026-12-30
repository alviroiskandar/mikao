import type { Draft } from "../notes/draft";
import { lengthOf } from "../notes/length";
import type { Account } from "../pagedata.gen";
import { canBeSent, type Target, whyNot } from "./state";
import type { CrossPosting } from "./useCrossPost";

/** How much something matters, the most first. */
const levels = ["bad", "warning", "waiting", "good"] as const;

/** One thing to know of an account that posts a draft. */
export interface Sign {
  level: (typeof levels)[number];
  /** Two or three words, for a row that is closed. */
  short: string;
  /** The same as sentences, or nothing if the row says it in another way. */
  text: string;
  /** Nothing can be sent before it is dealt with. */
  blocks?: boolean;
}

/** Says how far a text is beyond what the server of an account takes. */
function tooLong(target: Target, cross: CrossPosting, draft: Draft) {
  const rules = cross.limits[target.id];
  const limit = rules?.textLimit ?? 0;
  if (rules === undefined || limit === 0) return null;
  const length = lengthOf(target.text ?? draft.text, draft.cw, rules);
  return length > limit ? { length, limit, over: length - limit } : null;
}

function outcomeOf({ outcome, message }: Target): Sign[] {
  switch (outcome) {
    case null:
      return [];
    case "posted":
    case "scheduled": {
      const short = outcome === "posted" ? "Posted" : "Scheduled";
      const done: Sign = { level: "good", short, text: "" };
      return message
        ? [{ level: "warning", short: "Audience changed", text: message }, done]
        : [done];
    }
    case "asked":
      return [
        {
          level: "waiting",
          short: "No answer yet",
          text: "It may be posted, or on its way.",
        },
      ];
    case "sending":
      return [
        {
          level: "waiting",
          short: "On its way",
          text: "Its server has not answered yet. mikao looks again.",
        },
      ];
    case "unknown":
      return [{ level: "bad", short: "Unknown", text: "", blocks: true }];
  }
  const why =
    message ||
    (outcome === "not_sent" ? "Nothing is wrong with this account." : "");
  return [{ level: "bad", short: "Not posted", text: `Not posted. ${why}` }];
}

/** Returns what there is to know of an account, the most serious first. */
export function signsOf(
  target: Target,
  account: Account | undefined,
  cross: CrossPosting,
  draft: Draft,
): Sign[] {
  const signs = outcomeOf(target);
  if (!canBeSent(target)) return signs;
  if (account === undefined) {
    const text = "This account is not connected any more.";
    return [{ level: "bad", short: "Removed", text, blocks: true }];
  }
  const reason = whyNot(account);
  if (reason) {
    const text = `It cannot post: ${reason}`;
    signs.push({ level: "bad", short: "Cannot post", text, blocks: true });
    return signs;
  }
  const opinion = cross.opinions[target.id];
  const long = tooLong(target, cross, draft);
  if (long) {
    signs.unshift({
      level: "bad",
      short: `${long.over} too long`,
      text: `The text has ${long.length} characters, and this server takes ${long.limit}. Shorten it, or write another text for this account.`,
      blocks: true,
    });
  } else if (opinion?.problem && !target.message) {
    // It can be out of date, so it keeps nobody from trying.
    const text = opinion.problem;
    signs.push({ level: "bad", short: "Cannot post", text });
  }
  for (const [i, text] of (opinion?.hints ?? []).entries()) {
    const short = opinion?.signs[i] ?? "Differs";
    signs.push({ level: "warning", short, text });
  }
  return signs.sort(
    (a, b) => levels.indexOf(a.level) - levels.indexOf(b.level),
  );
}

/** Whether an account has a problem with which nothing can be sent. */
export const isStopped = (cross: CrossPosting, draft: Draft) =>
  cross.cross.targets.some(
    (target) =>
      canBeSent(target) &&
      signsOf(
        target,
        cross.all.find(({ id }) => id === target.id),
        cross,
        draft,
      ).some(({ blocks }) => blocks),
  );

/**
 * Says what keeps a draft from being sent, or may do so, in a sentence for the
 * button. The accounts can be out of sight.
 */
export function standsInTheWay(cross: CrossPosting, draft: Draft): string {
  const bad = cross.cross.targets.filter((target) => {
    if (target.outcome !== null && !canBeSent(target)) return false;
    const account = cross.all.find(({ id }) => id === target.id);
    return signsOf(target, account, cross, draft).some(
      // What was refused before can be tried again as it is.
      ({ level, short }) => level === "bad" && short !== "Not posted",
    );
  });
  const unknown = cross.cross.targets.filter(
    ({ outcome }) => outcome === "unknown",
  );
  if (unknown.length > 0) {
    return `Say first whether it was posted with ${
      unknown.length === 1 ? "the account" : `the ${unknown.length} accounts`
    } where that is unknown.`;
  }
  if (bad.length === 0) return "";
  // That of the page always posts, so there is nothing to uncheck.
  if (bad.some(({ id }) => id === cross.account.id)) {
    return bad.length > 1
      ? `${bad.length} accounts have a problem. Open them to see what it is.`
      : "The account of this page has a problem. Open it to see what it is.";
  }
  return bad.length > 1
    ? `${bad.length} accounts have a problem. Open them to fix it, or uncheck them.`
    : "One account has a problem. Open it to fix it, or uncheck it.";
}
