import { useAccounts } from "../accounts";
import { PagedNotes } from "../notes/PagedNotes";
import type { Timeline as Data } from "../pagedata.gen";
import { useWords } from "../words";

export function Timeline({ data: { name, notes, first } }: { data: Data }) {
  const words = useWords();
  const { current } = useAccounts();
  return (
    <>
      <h1>{words.timelines[name]}</h1>
      <PagedNotes
        page={notes}
        first={first}
        path={`/${name}`}
        source={`/timelines/${name}`}
        empty={`There are no ${words.note}s yet.`}
        end={
          name === "home" && current?.can.homeEnds
            ? "The server keeps only the newest posts of a home timeline. Older ones are on the pages of their authors."
            : undefined
        }
        timeline={name}
      />
    </>
  );
}
