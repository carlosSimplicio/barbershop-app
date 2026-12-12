/* eslint-disable jsx-a11y/no-noninteractive-tabindex -- Keyboard users need to focus the scrollable table region. */
import { useId, type ReactNode } from "react";

import styles from "./data-table.module.css";

export type DataTableProps<Row extends { id: string }> = {
  caption: string;
  columns: readonly {
    title: string;
    numeric?: boolean;
    render: (row: Row) => ReactNode;
  }[];
  rows: readonly Row[];
};

export function DataTable<Row extends { id: string }>({
  caption,
  columns,
  rows,
}: DataTableProps<Row>) {
  const captionId = useId();

  return (
    <div
      aria-labelledby={captionId}
      className={styles.region}
      role="region"
      tabIndex={0}
    >
      <table className={styles.table}>
        <caption id={captionId}>{caption}</caption>
        <thead>
          <tr>
            {columns.map(({ title, numeric }) => (
              <th
                key={title}
                scope="col"
                className={numeric ? styles.numeric : undefined}
              >
                {title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id}>
              {columns.map(({ title, numeric, render }) => (
                <td
                  key={title}
                  className={numeric ? styles.numeric : undefined}
                >
                  {render(row)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
