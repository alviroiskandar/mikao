import { useAccounts } from "./accounts";
import type { TimelineName, View, Visibility, Words } from "./pagedata.gen";

/** What the users of a server call the things on a page. */
export interface Vocabulary {
  note: string;
  Note: string;
  renote: string;
  Renote: string;
  renoted: string;
  Renoted: string;
  /** What the button says that adds a heart, if a note takes nothing else. */
  Like: string;
  /** What the account has added to a note. */
  reaction: string;
  Reaction: string;
  /** What somebody has done to a note who reacted. */
  reactedTo: string;
  /** Whether it matters with what somebody has reacted. */
  reactionsDiffer: boolean;
  /** What somebody has done who has written something. */
  posted: string;
  Reactions: string;
  visibilities: Record<Visibility, string>;
  /** The same for choosing one, with who can see the note. */
  audiences: Record<Visibility, string>;
  timelines: Record<TimelineName, string>;
}

const vocabularies: Record<Words, Vocabulary> = {
  notes: {
    note: "note",
    Note: "Note",
    renote: "renote",
    Renote: "Renote",
    renoted: "renoted",
    Renoted: "Renoted",
    Like: "Like",
    reaction: "reaction",
    Reaction: "Reaction",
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
    audiences: {
      public: "Public: everybody",
      home: "Home: everybody, but only in home timelines",
      followers: "Followers only",
      specified: "Direct: only the users you choose",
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
    Renote: "Boost",
    renoted: "boosted",
    Renoted: "Boosted",
    Like: "Favourite",
    reaction: "favourite",
    Reaction: "Favourite",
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
    audiences: {
      public: "Public: everybody",
      home: "Quiet public: everybody, but not in public timelines",
      followers: "Followers, and the users whom it names",
      specified: "Private mention: only the users you choose",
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
