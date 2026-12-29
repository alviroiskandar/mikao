import {
  Building2,
  Globe,
  House,
  type LucideIcon,
  UsersRound,
} from "lucide-react";
import { useContext } from "react";

import { useAccounts } from "../accounts";
import { Link } from "../Link";
import { AccountPath } from "../notes/account";
import { PagedNotes } from "../notes/PagedNotes";
import type { Timeline as Data, TimelineName } from "../pagedata.gen";
import { useWords } from "../words";

const icons: Record<TimelineName, LucideIcon> = {
  home: House,
  local: Building2,
  social: UsersRound,
  global: Globe,
};

/** A timeline of an account; the server decides what is in it. */
export function Timeline({ data: { name, notes, first } }: { data: Data }) {
  const words = useWords();
  const base = useContext(AccountPath);
  const { current } = useAccounts();
  return (
    <PagedNotes
      heading={<h1>{words.timelines[name]}</h1>}
      navigation={
        <>
          {/* One that its server turns off is there, too, and its page says so: to
          know before would take another call for every page. */}
          <nav className="tabs" aria-label="Timelines">
            {current?.can.timelines.map((other) => {
              const Icon = icons[other];
              return (
                <Link
                  key={other}
                  href={`${base}/${other}`}
                  aria-current={other === name ? "page" : undefined}
                >
                  <Icon />
                  {words.timelines[other]}
                </Link>
              );
            })}
          </nav>
        </>
      }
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
  );
}
