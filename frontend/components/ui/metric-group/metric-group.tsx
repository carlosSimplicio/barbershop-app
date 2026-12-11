import type { Key } from "react";

import styles from "./metric-group.module.css";

export type Metric = {
  key: Key;
  label: string;
  value: string;
};

export type MetricGroupProps = {
  label: string;
  metrics: readonly Metric[];
  busy?: boolean;
};

/** Read-only indicators of one context, each with a visible label and a formatted value. */
export function MetricGroup({
  label,
  metrics,
  busy = false,
}: MetricGroupProps) {
  return (
    <dl aria-label={label} aria-busy={busy} className={styles.group}>
      {metrics.map((metric) => (
        <div className={styles.metric} key={metric.key}>
          <dt>{metric.label}</dt>
          <dd>{metric.value}</dd>
        </div>
      ))}
    </dl>
  );
}
