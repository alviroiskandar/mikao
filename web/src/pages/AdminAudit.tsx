import { Administration, Pager } from "../Administration";
import type { Actor, AdminAudit as Data } from "../pagedata.gen";
import { Time } from "../Time";

export function AdminAudit({ data }: { data: Data }) {
  const { items, next } = data.entries;
  return (
    <Administration section="/admin/audit">
      <h1>Audit log</h1>
      {items.length === 0 ? (
        <p>There are no entries here.</p>
      ) : (
        <div className="table">
          <table>
            <thead>
              <tr>
                <th scope="col">Time</th>
                <th scope="col">Who</th>
                <th scope="col">Action</th>
                <th scope="col">To what</th>
                <th scope="col">Details</th>
              </tr>
            </thead>
            <tbody>
              {items.map((entry) => (
                <tr key={entry.id}>
                  <td>
                    <Time value={entry.at} exact />
                  </td>
                  <td>{describe(entry.actor)}</td>
                  <td>{words(entry.action)}</td>
                  <td>{entry.subject.name}</td>
                  <td>
                    {Object.entries(entry.details)
                      .map(([name, value]) => `${words(name)}: ${value}`)
                      .join(", ")}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pager path="/admin/audit" first={data.first} next={next} />
    </Administration>
  );
}

/** Makes "user.change_role" readable, whatever actions there will be. */
const words = (code: string) => code.replace(".", ": ").replaceAll("_", " ");

/** The user root of mikao is not the one of the operating system. */
const describe = ({ kind, name }: Actor) =>
  kind === "user" ? name : `${name} (${words(kind)})`;
