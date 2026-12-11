import {
  useEffect,
  useMemo,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import {
  Button,
  LocalTimeField,
  ModalActions,
  TextareaField,
} from "@/components/ui";
import type {
  EditScheduleBlock,
  ScheduleBlock,
} from "@/lib/professionals/schedule-blocks-api";
import {
  blockChanges,
  MAX_BLOCK_REASON_CODE_POINTS,
  type ScheduleBlockValues,
} from "@/lib/professionals/schedule-blocks";
import {
  localTimeAt,
  localTimeFormatter,
  type LocalTime,
} from "@/lib/time/local-time";
import styles from "./schedule-blocks.module.css";

type BlockDraft = {
  initial: ScheduleBlock | undefined;
  start?: LocalTime;
  end?: LocalTime;
  reason?: string;
};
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
  saveRef: React.RefObject<HTMLButtonElement | null>;
  formRef: React.RefObject<HTMLFormElement | null>;
};

const maxTimeout = 2 ** 31 - 1;

function changedTime(draft: LocalTime, recorded: string | undefined) {
  return recorded &&
    draft.timestamp &&
    Date.parse(draft.timestamp) === Date.parse(recorded)
    ? undefined
    : draft;
}

function normalizeReason(reason: string) {
  return reason.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, "");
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
  saveRef,
  formRef,
}: Props) {
  const formatter = useMemo(() => localTimeFormatter(timeZone), [timeZone]);
  const recordedStart = initial?.starts_at;
  const confirmedStart = useMemo(
    () => localTimeAt(recordedStart, formatter),
    [recordedStart, formatter],
  );
  const [draft, setDraft] = useState<BlockDraft>({ initial });
  const [reachedStart, setReachedStart] = useState(() =>
    recordedStart && Date.parse(recordedStart) <= Date.now()
      ? recordedStart
      : undefined,
  );
  const startLocked =
    initial?.status === "ongoing" ||
    (recordedStart !== undefined && reachedStart === recordedStart);
  const start = startLocked ? confirmedStart : (draft.start ?? confirmedStart);

  useEffect(() => {
    if (!recordedStart || startLocked) return;
    const deadline = Date.parse(recordedStart);
    let timeout: ReturnType<typeof setTimeout>;
    function schedule() {
      const remaining = deadline - Date.now();
      timeout = setTimeout(
        () => {
          if (Date.now() >= deadline) setReachedStart(recordedStart);
          else schedule();
        },
        Math.max(0, Math.min(remaining, maxTimeout)),
      );
    }
    schedule();
    return () => clearTimeout(timeout);
  }, [recordedStart, startLocked]);
  const recordedEnd = initial?.ends_at;
  const confirmedEnd = useMemo(
    () => localTimeAt(recordedEnd, formatter),
    [recordedEnd, formatter],
  );
  const end = draft.end ?? confirmedEnd;
  const confirmedReason = initial?.reason ?? "";
  const reason = draft.reason ?? confirmedReason;
  const [validated, setValidated] = useState(false);
  const startsAt = start.timestamp;
  const endsAt = end.timestamp;
  const normalizedReason = normalizeReason(reason);

  if (draft.initial !== initial) {
    // Adopt confirmed values that already match the draft so later conflicts cannot revive them as edits.
    setDraft({
      initial,
      start:
        draft.start && !startLocked
          ? changedTime(draft.start, recordedStart)
          : undefined,
      end: draft.end && changedTime(draft.end, recordedEnd),
      reason:
        normalizedReason === (draft.initial?.reason ?? "") ||
        normalizedReason === confirmedReason
          ? undefined
          : draft.reason,
    });
  }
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
      ref={formRef}
      tabIndex={-1}
      className={styles.panel}
      aria-label="Dados do bloqueio"
      noValidate
      onSubmit={save}
    >
      <p>
        Fuso horário <strong>{timeZone}</strong>
      </p>
      <LocalTimeField
        label="Início"
        draft={start}
        formatter={formatter}
        disabled={locked}
        readOnly={startLocked}
        hint={
          startLocked
            ? "O início é preservado após o bloqueio começar."
            : undefined
        }
        onChange={(value) => {
          setDraft((current) => ({
            ...current,
            start: changedTime(value, recordedStart),
          }));
          onStartChange();
        }}
        error={validated ? startError : undefined}
      />
      <LocalTimeField
        label="Fim"
        draft={end}
        formatter={formatter}
        disabled={locked}
        onChange={(value) =>
          setDraft((current) => ({
            ...current,
            end: changedTime(value, recordedEnd),
          }))
        }
        error={validated ? endError : undefined}
      />
      <TextareaField
        label="Motivo"
        value={reason}
        hint={`Opcional, até ${MAX_BLOCK_REASON_CODE_POINTS} caracteres.`}
        disabled={locked}
        rows={3}
        onChange={(event) => {
          const value = event.target.value;
          setDraft((current) => ({
            ...current,
            reason: value === confirmedReason ? undefined : value,
          }));
        }}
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
        <Button ref={saveRef} type="submit" disabled={locked || !!unchanged}>
          {submitting ? "Salvando…" : "Salvar"}
        </Button>
      </ModalActions>
    </form>
  );
}
