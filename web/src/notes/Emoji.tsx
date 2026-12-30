import { useCallback, useState } from "react";

import { webUrl } from "./url";

interface Props {
  /** Without colons. */
  name: string;
  url: string | undefined;
  /** Whether resting on it says its name, which something else may do. */
  titled?: boolean | undefined;
}

/** Of its URL, which a page can repeat thousands of times. */
const maxLength = 400;

/** A custom emoji, or its name if there is no image or it fails. */
export function CustomEmoji({ name, url, titled = true }: Props) {
  const [failed, setFailed] = useState("");
  const src = url && url.length <= maxLength ? webUrl(url)?.href : undefined;
  const text = `:${name}:`;

  // An image in the document may have failed before React listened.
  const check = useCallback((image: HTMLImageElement | null) => {
    if (image?.complete && image.naturalWidth === 0) {
      image.decode?.().catch(() => setFailed(image.src));
    }
  }, []);

  if (src === undefined || src === failed) return text;
  return (
    <img
      ref={check}
      className="emoji"
      src={src}
      alt={text}
      title={titled ? text : undefined}
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      onError={() => setFailed(src)}
    />
  );
}
