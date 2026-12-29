import { Pager } from "../Pager";
import type { Actor, AdminAudit as Data } from "../pagedata.gen";
import { Table } from "../Table";
import { Time } from "../Time";

export function AdminAudit({ data }: { data: Data }) {
  const { items, next } = data.entries;
  return (
    <>
      <h1>Audit log</h1>
      {items.length === 0 ? (
        <p>There are no entries here.</p>
      ) : (
        <Table
          columns={["Action", "Time", "Who", "To what", "Details"]}
          rows={items.map((entry) => ({
            key: entry.id,
            cells: [
              <strong key="action">{words(entry.action)}</strong>,
              <Time key="time" value={entry.at} exact />,
              describe(entry.actor),
              entry.subject.name,
              Object.entries(entry.details)
                .map(([name, value]) => `${words(name)}: ${value}`)
                .join(", "),
            ],
          }))}
        />
      )}
      <Pager path="/admin/audit" first={data.first} next={next} />
    </>
  );
}

/** Makes "user.change_role" readable, whatever actions there will be. */
const words = (code: string) => code.replace(".", ": ").replaceAll("_", " ");

/** The user root of mikao is not the one of the operating system. */
const describe = ({ kind, name }: Actor) =>
  kind === "user" ? name : `${name} (${words(kind)})`;
