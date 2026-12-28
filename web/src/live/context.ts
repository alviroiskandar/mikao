import { createContext, useContext, useEffect, useState } from "react";

import type { View } from "../pagedata.gen";
import { Stream } from "./stream";

export const StreamContext = createContext(new Stream());
export const useStream = () => useContext(StreamContext);

/**
 * Holds the stream of the document, for the account of the view. on is
 * false on the server.
 */
export function useDocumentStream({ account }: View, on: boolean): Stream {
  const [stream] = useState(() => new Stream());
  const usable =
    on && account?.state === "active" && account.can.live ? account : null;
  // Each view has an object of its own for the same account.
  // biome-ignore lint/correctness/useExhaustiveDependencies: see above
  useEffect(() => {
    if (usable === null) return;
    stream.connect(usable);
    return () => stream.disconnect();
  }, [stream, usable?.id, usable?.address]);
  return stream;
}
