import { useState } from "react";

import type { Reaction } from "../pagedata.gen";
import { useWords } from "../words";
import { CustomEmoji } from "./Emoji";

/** A note can have thousands of different ones. */
const maxShown = 30;

export function Reactions({ reactions }: { reactions: Reaction[] }) {
  const [all, setAll] = useState(false);
  const words = useWords();
  if (reactions.length === 0) return null;
  const shown = all
    ? reactions
    : reactions.filter(({ mine }, index) => mine || index < maxShown);
  const rest = reactions.length - shown.length;
  return (
    <ul className="reactions" aria-label={words.Reactions}>
      {shown.map(({ reaction, url, count, mine }) => (
        <li key={reaction} className={mine ? "mine" : undefined}>
          <ReactionEmoji reaction={reaction} url={url} /> {count}
          {mine && <span className="visually-hidden"> (one is yours)</span>}
        </li>
      ))}
      {rest > 0 && (
        <li className="more">
          <button type="button" onClick={() => setAll(true)}>
            {rest} more
          </button>
        </li>
      )}
    </ul>
  );
}

/** An emoji as Misskey names it in reactions: "👍" or ":name@host:". */
export function ReactionEmoji({
  reaction,
  url,
}: Pick<Reaction, "reaction" | "url">) {
  const name = /^:([^:@]+)(@[^:]*)?:$/.exec(reaction)?.[1];
  return (
    <span className="reaction">
      {name === undefined ? (
        <span className="emoji-sign">{reaction}</span>
      ) : (
        <CustomEmoji name={name} url={url} />
      )}
    </span>
  );
}
