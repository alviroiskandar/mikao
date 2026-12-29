import { useAccounts } from "./accounts";
import type { TimelineName, View, Visibility, Words } from "./pagedata.gen";

/** What the users of a server call the things on a page. */
export interface Vocabulary {
  note: string;
  Note: string;
  renote: string;
  renoted: string;
  /** What somebody has done to a note who reacted. */
  reactedTo: string;
  /** Whether it matters with what somebody has reacted. */
  reactionsDiffer: boolean;
  /** What somebody has done who has written something. */
  posted: string;
  Reactions: string;
  visibilities: Record<Visibility, string>;
  timelines: Record<TimelineName, string>;
}

const vocabularies: Record<Words, Vocabulary> = {
  notes: {
    note: "note",
    Note: "Note",
    renote: "renote",
    renoted: "renoted",
    reactedTo: "reacted to",
    reactionsDiffer: true,
    posted: "posted a note",
    Reactions: "Reactions",
    visibilities: {
      public: "Public",
      home: "Home",
      followers: "Followers",
      specified: "Direct",
    },
    timelines: {
      home: "Home",
      local: "Local",
      social: "Social",
      global: "Global",
    },
  },
  posts: {
    note: "post",
    Note: "Post",
    renote: "boost",
    renoted: "boosted",
    reactedTo: "favourited",
    reactionsDiffer: false,
    posted: "posted",
    Reactions: "Favourites",
    visibilities: {
      public: "Public",
      home: "Quiet public",
      followers: "Followers",
      specified: "Private mention",
    },
    timelines: {
      home: "Home",
      local: "Local",
      social: "Social",
      global: "Federated",
    },
  },
};

/** The words for the pages of an account, which its server decides. */
export const wordsOf = (account: View["account"]) =>
  vocabularies[account?.can.words ?? "notes"];

/** wordsOf for the account whose page is shown. */
export const useWords = () => wordsOf(useAccounts().current);
