/**
 * What has happened in this document that those who keep something have to
 * know. It is told from places that components cannot reach.
 */
export type Happened =
  /** Nobody is logged in any more, or somebody else. */
  | { what: "forgotten" }
  /** mikao has shown who is logged in, for a question asked at this time. */
  | { what: "proved"; at: number }
  /** The session may have ended. */
  | { what: "doubted" }
  /**
   * Something is being changed, or was, or perhaps was. The path is that of
   * the operation, below that of the account if it belongs to one.
   */
  | {
      what: "changing" | "changed";
      accountId: string | null;
      path: string;
    };

type Listener = (happened: Happened) => void;

const listeners = new Set<Listener>();

/** Calls listener with everything that is told. Returns its end. */
export function listenToAll(listener: Listener): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function tell(happened: Happened) {
  for (const listener of [...listeners]) listener(happened);
}
