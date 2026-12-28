import { useEffect, useState } from "react";
import { flushSync } from "react-dom";

/**
 * State for what is shown only once, such as a password that mikao made up.
 * It is kept until the reader leaves the page. Browsers may keep a page
 * they leave, to show it again on the way back, hence the event. It must be
 * gone before the page is frozen, so React may not put that off.
 */
export function useSecret<T>() {
  const [secret, setSecret] = useState<T>();
  useEffect(() => {
    const forget = () => flushSync(() => setSecret(undefined));
    addEventListener("pagehide", forget);
    return () => removeEventListener("pagehide", forget);
  }, []);
  return [secret, setSecret] as const;
}
