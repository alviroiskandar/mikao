import type { ReactNode } from "react";

export interface Row {
  key: string;
  /** One for each column. */
  cells: ReactNode[];
}

/**
 * A table. Small screens show each row as a list, for which each cell has the
 * name of its column. Browsers may then take the elements for none of a table
 * any more, hence the roles.
 */
export function Table({ columns, rows }: { columns: string[]; rows: Row[] }) {
  return (
    <div className="table">
      {/* biome-ignore-start lint/a11y/noRedundantRoles: see above */}
      <table role="table">
        <thead role="rowgroup">
          <tr role="row">
            {columns.map((column) => (
              <th key={column} scope="col" role="columnheader">
                {column}
              </th>
            ))}
          </tr>
        </thead>
        <tbody role="rowgroup">
          {rows.map(({ key, cells }) => (
            <tr key={key} role="row">
              {cells.map((cell, index) => (
                <td
                  key={columns[index]}
                  role="cell"
                  data-label={columns[index]}
                >
                  {cell}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {/* biome-ignore-end lint/a11y/noRedundantRoles: see above */}
    </div>
  );
}
