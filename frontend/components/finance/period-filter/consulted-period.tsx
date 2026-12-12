import { civilDateLabel } from "@/lib/finance/period";

import styles from "./period-filter.module.css";

/** Names the dates of the results, because the fields may hold dates that were not submitted yet. */
export function ConsultedPeriod({
  start,
  end,
}: {
  start: string;
  end: string;
}) {
  return (
    <p className={styles.consulted}>
      Período consultado: {civilDateLabel(start)} a {civilDateLabel(end)}
    </p>
  );
}
