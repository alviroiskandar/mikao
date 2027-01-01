import { ExternalLink } from "lucide-react";

import { encode, useAccountPages } from "../notes/account";
import { External } from "../notes/External";
import { PagedNotes } from "../notes/PagedNotes";
import type { HashtagNotes as Data } from "../pagedata.gen";
import { useWords } from "../words";

/** The notes with a hashtag that the account's server knows. */
export function Hashtag({ data: { hashtag, notes, first } }: { data: Data }) {
  const pages = useAccountPages();
  const { note } = useWords();
  const there = pages.tagThere(hashtag);
  return (
    <PagedNotes
      heading={
        <h1 className="hashtag" title={`#${hashtag}`}>
          #{hashtag}
        </h1>
      }
      navigation={
        there && (
          <p>
            <External className="button" url={there}>
              <ExternalLink />
              Open on {pages.host}
            </External>
          </p>
        )
      }
      page={notes}
      first={first}
      path={`/tags/${encode(hashtag)}`}
      source={`/hashtags/${encode(hashtag)}/notes`}
      empty={`The server knows no ${note}s with this hashtag.`}
    />
  );
}
