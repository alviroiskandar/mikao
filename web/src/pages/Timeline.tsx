import { timelineLabels } from "../AccountNavigation";
import { PagedNotes } from "../notes/PagedNotes";
import type { Timeline as Data } from "../pagedata.gen";

export function Timeline({ data: { name, notes, first } }: { data: Data }) {
  return (
    <>
      <h1>{timelineLabels[name]}</h1>
      <PagedNotes
        page={notes}
        first={first}
        path={`/${name}`}
        source={`/timelines/${name}`}
        empty="There are no notes yet."
        timeline={name}
      />
    </>
  );
}
