import type { ReactNode } from "react";

import { resolveLocalTime, type LocalTime } from "@/lib/time/local-time";

import { SelectField } from "../select-field/select-field";
import { TextField } from "../text-field/text-field";
import styles from "./local-time-field.module.css";

export type LocalTimeFieldProps = {
  label: string;
  draft: LocalTime;
  formatter: Intl.DateTimeFormat;
  /** Restricts the choice to the time of this civil date, in YYYY-MM-DD. */
  day?: string;
  disabled: boolean;
  readOnly?: boolean;
  hint?: ReactNode;
  error?: ReactNode;
  onChange: (draft: LocalTime) => void;
};

const secondsPerMinute = 60;
const timePosition = "YYYY-MM-DDT".length;
const offsetPosition = "YYYY-MM-DDTHH:mm:ss".length;

export function LocalTimeField({
  label,
  draft,
  formatter,
  day,
  disabled,
  readOnly = false,
  hint,
  error,
  onChange,
}: LocalTimeFieldProps) {
  return (
    <>
      <TextField
        label={label}
        type={day ? "time" : "datetime-local"}
        fieldClassName={styles.field}
        step={secondsPerMinute}
        required
        value={day ? draft.value.slice(timePosition) : draft.value}
        readOnly={readOnly}
        hint={hint}
        onChange={(event) => {
          if (readOnly) return;
          const { value } = event.target;
          onChange(
            resolveLocalTime(
              day && value ? `${day}T${value}` : value,
              formatter,
            ),
          );
        }}
        disabled={disabled}
        error={error}
      />
      {draft.options.length > 1 ? (
        <SelectField
          label={`Deslocamento do ${label.toLocaleLowerCase("pt-BR")}`}
          value={draft.timestamp}
          onChange={(event) =>
            onChange({ ...draft, timestamp: event.target.value })
          }
          disabled={disabled || readOnly}
        >
          {draft.options.map((option) => (
            <option key={option} value={option}>
              UTC
              {option.endsWith("Z") ? "+00:00" : option.slice(offsetPosition)}
            </option>
          ))}
        </SelectField>
      ) : null}
    </>
  );
}
