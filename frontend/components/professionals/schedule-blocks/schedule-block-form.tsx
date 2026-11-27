import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import {
  Button,
  ModalActions,
  SelectField,
  TextareaField,
  TextField,
} from "@/components/ui";
import {
  scheduleBlockTimeFormatter,
  scheduleBlockTimeOptions,
} from "@/lib/professionals/schedule-block-time";
import { MAX_BLOCK_REASON_CODE_POINTS } from "@/lib/professionals/schedule-blocks";
import styles from "./schedule-blocks.module.css";

export type ScheduleBlockValues = {
  starts_at: string;
  ends_at: string;
  reason: string | null;
};

type DraftTime = { value: string; preferred?: string };
type Props = {
  timeZone: string;
  disabled: boolean;
  submitting: boolean;
  notice?: ReactNode;
  onSave: (values: ScheduleBlockValues) => void;
  onCancel: () => void;
};

type TimeFieldProps = {
  label: string;
  draft: DraftTime;
  options: string[];
  disabled: boolean;
  error?: string;
  onChange: (draft: DraftTime) => void;
};

function blockTimeValue(draft: DraftTime, options: string[]) {
  return draft.preferred && options.includes(draft.preferred)
    ? draft.preferred
    : options[0];
}

function BlockTimeField({
  label,
  draft,
  options,
  disabled,
  error,
  onChange,
}: TimeFieldProps) {
  return (
    <>
      <TextField
        label={label}
        type="datetime-local"
        step={60}
        required
        value={draft.value}
        onChange={(event) => onChange({ value: event.target.value })}
        disabled={disabled}
        error={error}
      />
      {options.length > 1 ? (
        <SelectField
          label={`Deslocamento do ${label.toLocaleLowerCase("pt-BR")}`}
          value={blockTimeValue(draft, options)}
          onChange={(event) =>
            onChange({ ...draft, preferred: event.target.value })
          }
          disabled={disabled}
        >
          {options.map((option) => (
            <option key={option} value={option}>
              UTC{option.endsWith("Z") ? "+00:00" : option.slice(19)}
            </option>
          ))}
        </SelectField>
      ) : null}
    </>
  );
}

export function ScheduleBlockForm({
  timeZone,
  disabled,
  submitting,
  notice,
  onSave,
  onCancel,
}: Props) {
  const [start, setStart] = useState<DraftTime>({ value: "" });
  const [end, setEnd] = useState<DraftTime>({ value: "" });
  const [reason, setReason] = useState("");
  const [validated, setValidated] = useState(false);
  const formatter = useMemo(
    () => scheduleBlockTimeFormatter(timeZone),
    [timeZone],
  );
  const startOptions = scheduleBlockTimeOptions(start.value, formatter);
  const endOptions = scheduleBlockTimeOptions(end.value, formatter);
  const startsAt = blockTimeValue(start, startOptions);
  const endsAt = blockTimeValue(end, endOptions);
  const normalizedReason = reason.replace(
    /^\p{White_Space}+|\p{White_Space}+$/gu,
    "",
  );
  const startError = !startsAt
    ? "Informe um início válido no fuso indicado."
    : undefined;
  const endError = !endsAt
    ? "Informe um fim válido no fuso indicado."
    : startsAt && Date.parse(endsAt) <= Date.parse(startsAt)
      ? "Informe um fim posterior ao início."
      : undefined;
  const reasonError =
    [...normalizedReason].length > MAX_BLOCK_REASON_CODE_POINTS ||
    normalizedReason.includes("\0")
      ? `Informe um motivo com até ${MAX_BLOCK_REASON_CODE_POINTS} caracteres válidos.`
      : undefined;
  const locked = disabled || submitting;

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (locked) return;
    setValidated(true);
    if (!startsAt || !endsAt || endError || reasonError) return;
    onSave({
      starts_at: startsAt,
      ends_at: endsAt,
      reason: normalizedReason || null,
    });
  }

  return (
    <form
      className={styles.panel}
      aria-label="Dados do bloqueio"
      noValidate
      onSubmit={save}
    >
      <p>
        Fuso horário <strong>{timeZone}</strong>
      </p>
      <BlockTimeField
        label="Início"
        draft={start}
        options={startOptions}
        disabled={locked}
        onChange={setStart}
        error={validated ? startError : undefined}
      />
      <BlockTimeField
        label="Fim"
        draft={end}
        options={endOptions}
        disabled={locked}
        onChange={setEnd}
        error={validated ? endError : undefined}
      />
      <TextareaField
        label="Motivo"
        value={reason}
        hint={`Opcional, até ${MAX_BLOCK_REASON_CODE_POINTS} caracteres.`}
        disabled={locked}
        rows={3}
        onChange={(event) => setReason(event.target.value)}
        error={validated ? reasonError : undefined}
      />
      {notice}
      <ModalActions>
        <Button
          type="button"
          variant="secondary"
          disabled={submitting}
          onClick={onCancel}
        >
          Cancelar
        </Button>
        <Button type="submit" disabled={locked}>
          {submitting ? "Salvando…" : "Salvar"}
        </Button>
      </ModalActions>
    </form>
  );
}
