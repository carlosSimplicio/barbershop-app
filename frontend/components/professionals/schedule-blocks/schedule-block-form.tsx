import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import {
  Button,
  ModalActions,
  SelectField,
  TextareaField,
  TextField,
} from "@/components/ui";
import {
  scheduleBlockTimeDraft,
  scheduleBlockTimeFormatter,
  scheduleBlockTimeOptions,
} from "@/lib/professionals/schedule-block-time";
import type {
  EditScheduleBlock,
  ScheduleBlock,
} from "@/lib/professionals/schedule-blocks-api";
import {
  blockChanges,
  MAX_BLOCK_REASON_CODE_POINTS,
  type ScheduleBlockValues,
} from "@/lib/professionals/schedule-blocks";
import styles from "./schedule-blocks.module.css";

type DraftTime = { value: string; preferred?: string };
export type ScheduleBlockSubmission =
  | { kind: "create"; values: ScheduleBlockValues }
  | { kind: "edit"; changes: EditScheduleBlock };
type Props = {
  timeZone: string;
  initial?: ScheduleBlock;
  disabled: boolean;
  submitting: boolean;
  notice?: ReactNode;
  startInPast?: boolean;
  onStartChange: () => void;
  onSave: (submission: ScheduleBlockSubmission) => void;
  onCancel: () => void;
};

type TimeFieldProps = {
  label: string;
  draft: DraftTime;
  options: string[];
  disabled: boolean;
  readOnly?: boolean;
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
  readOnly = false,
  error,
  onChange,
}: TimeFieldProps) {
  return (
    <>
      <TextField
        label={label}
        type="datetime-local"
        fieldClassName={styles.timeField}
        step={60}
        required
        value={draft.value}
        readOnly={readOnly}
        onChange={(event) => {
          if (!readOnly) onChange({ value: event.target.value });
        }}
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
          disabled={disabled || readOnly}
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
  initial,
  disabled,
  submitting,
  notice,
  startInPast,
  onStartChange,
  onSave,
  onCancel,
}: Props) {
  const formatter = useMemo(
    () => scheduleBlockTimeFormatter(timeZone),
    [timeZone],
  );
  const [start, setStart] = useState<DraftTime>(() =>
    initial
      ? scheduleBlockTimeDraft(initial.starts_at, formatter)
      : { value: "" },
  );
  const [end, setEnd] = useState<DraftTime>(() =>
    initial
      ? scheduleBlockTimeDraft(initial.ends_at, formatter)
      : { value: "" },
  );
  const [reason, setReason] = useState(initial?.reason ?? "");
  const [validated, setValidated] = useState(false);
  const startOptions = scheduleBlockTimeOptions(start.value, formatter);
  const endOptions = scheduleBlockTimeOptions(end.value, formatter);
  const startsAt = blockTimeValue(start, startOptions);
  const endsAt = blockTimeValue(end, endOptions);
  const normalizedReason = reason.replace(
    /^\p{White_Space}+|\p{White_Space}+$/gu,
    "",
  );
  const startError = startInPast
    ? "O horário de início já passou. Escolha um horário futuro."
    : !startsAt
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
  const values: ScheduleBlockValues | null =
    startsAt && endsAt
      ? {
          starts_at: startsAt,
          ends_at: endsAt,
          reason: normalizedReason || null,
        }
      : null;
  const changes = initial && values ? blockChanges(initial, values) : null;
  const unchanged = changes !== null && Object.keys(changes).length === 0;

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (locked || unchanged) return;
    setValidated(true);
    if (!values || startError || endError || reasonError) return;
    onSave(changes ? { kind: "edit", changes } : { kind: "create", values });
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
        readOnly={initial?.status === "ongoing"}
        onChange={(draft) => {
          setStart(draft);
          onStartChange();
        }}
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
        <Button type="submit" disabled={locked || !!unchanged}>
          {submitting ? "Salvando…" : "Salvar"}
        </Button>
      </ModalActions>
    </form>
  );
}
