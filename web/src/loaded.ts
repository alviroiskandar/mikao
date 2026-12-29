import { createContext, useContext } from "react";

/** How the data of a page has come to be there. */
export interface Loaded {
  /** It is as the reader left it, and mikao has not told yet how it is now. */
  isOld: boolean;
  /** mikao is being asked how it is now. */
  isAsking: boolean;
  /** Why that is not known, if it failed. */
  problem: string;
  /**
   * The data follows older data of the same visit, which the reader is looking
   * at. Lists go on with it and do not begin again.
   */
  goesOn: boolean;
  /** When it was asked for; null if it came with the document. */
  askedAt: number | null;
  /** Milliseconds between leaving the page and asking for it again. */
  pause: number;
}

export const loadedNow: Loaded = {
  isOld: false,
  isAsking: false,
  problem: "",
  goesOn: false,
  askedAt: null,
  pause: 0,
};

export const LoadedContext = createContext(loadedNow);
export const useLoaded = () => useContext(LoadedContext);
