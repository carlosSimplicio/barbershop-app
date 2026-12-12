import type { ComponentPropsWithRef, ReactNode } from "react";

import styles from "./checkbox-field.module.css";

export type CheckboxFieldProps = Omit<
  ComponentPropsWithRef<"input">,
  "type" | "children"
> & {
  label: ReactNode;
};

/** The label wraps the native control, so the whole line is the touch target. */
export function CheckboxField({
  className,
  label,
  ...props
}: CheckboxFieldProps) {
  return (
    <label
      className={className ? `${styles.field} ${className}` : styles.field}
    >
      <input {...props} type="checkbox" className={styles.control} />
      <span>{label}</span>
    </label>
  );
}
